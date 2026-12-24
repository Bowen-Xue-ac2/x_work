// Microsoft Graph file transfers. The Graph bearer never travels to the
// signed upload/download host. Incomplete uploads require an explicit resume.
import {createHash,randomUUID} from "node:crypto"
import {open,lstat,link,unlink} from "node:fs/promises"
import {join,dirname,isAbsolute} from "node:path"
import {Cache} from "./cache.mjs"
import {check,safe,UserError} from "./providers.mjs"

const partSize=16*320*1024
const transferKey=id=>["onedrive-upload",id]
const fingerprint=v=>createHash("sha256").update(v).digest("hex")
export function destination(value){
  let u
  try{u=new URL(value)}catch{throw new UserError("无效传输地址")}
  const ms=["1drv.com","onedrive.com","onedrive.live.com","microsoftpersonalcontent.com","sharepoint.com","sharepointonline.com"]
  check(u.protocol==="https:"&&!u.port&&!u.username&&!u.password&&ms.some(d=>u.hostname===d||u.hostname.endsWith("."+d)),"非 Microsoft 传输地址")
  return u
}
const summary=r=>({state:r.state,transferId:r.id,bytes:r.bytes,total:r.total,expires:r.expires,...r.item?{id:r.item}:{}})
function local(path){
  check(isAbsolute(path)&&!/^[/\\]{2}/.test(path),"请选择本地绝对路径")
  return path
}
async function part(f,size,at){
  const buf=Buffer.alloc(Math.min(partSize,size-at))
  let n=0
  while(n<buf.length){
    const {bytesRead}=await f.read(buf,n,buf.length-n,at+n)
    check(bytesRead,"源文件发生变化")
    n+=bytesRead
  }
  return buf
}
export class OneDriveFiles{
  constructor({send=fetch,cache=new Cache(),identity}={}){this.send=send;this.cache=cache;this.identity=identity}
  async request(url,opts={}){
    const r=await this.send(url,{...opts,redirect:"manual",signal:AbortSignal.timeout(180000)})
    check(r.ok,"OneDrive HTTP "+r.status)
    return r
  }
  async download(req,token){
    const output=local(req.input.output)
    try{await lstat(output);throw new UserError("文件已存在")}catch(e){if(e.code!=="ENOENT")throw e}
    const url=new URL("https://graph.microsoft.com/v1.0"+req.path)
    const r=await this.send(url,{headers:{authorization:"Bearer "+token},redirect:"manual",signal:AbortSignal.timeout(600000)})
    let content=r
    if([301,302,303,307,308].includes(r.status)){
      await r.body?.cancel()
      const to=destination(r.headers.get("location"))
      content=await this.send(to,{redirect:"manual",signal:AbortSignal.timeout(3600000)})
    }
    check(content.status===200&&content.body,"OneDrive · 无法下载 · HTTP "+content.status)
    const temp=join(dirname(output),"."+randomUUID()+".part")
    const fd=await open(temp,"wx",0o600)
    try{
      const hash=createHash("sha256")
      let size=0
      try{
        for await(const chunk of content.body){
          await fd.writeFile(chunk)
          hash.update(chunk);size+=chunk.length
        }
        const length=content.headers.get("content-length")
        check(!length||content.headers.has("content-encoding")||Number(length)===size,"下载长度与回执不一致")
        await fd.sync()
      }finally{await fd.close()}
      await link(temp,output)
      return {output,bytes:size,sha256:hash.digest("hex")}
    }finally{await unlink(temp).catch(()=>{})}
  }
  async upload(req,token,record){
    const {source,sha256}=req.input
    const s=await lstat(local(source))
    check(s.isFile()&&!s.isSymbolicLink(),"请选择普通文件")
    const f=await open(source,"r")
    const headers={authorization:"Bearer "+token}
    try{
      const sums=[],hash=createHash("sha256")
      for(let at=0;at<s.size;at+=partSize){
        const b=await part(f,s.size,at)
        hash.update(b);sums.push(fingerprint(b))
      }
      check(hash.digest("hex")===sha256,"源文件发生变化")
      const url=new URL("https://graph.microsoft.com/v1.0"+req.path)
      if(!record&&s.size<=4*1024*1024){
        const body=await part(f,s.size,0)
        check(fingerprint(body)===sha256,"源文件发生变化")
        url.searchParams.set("@microsoft.graph.conflictBehavior","fail")
        const r=await this.request(url,{method:"PUT",headers:{...headers,"content-type":"application/octet-stream"},body})
        const value=await r.json()
        check(value.id,"OneDrive 没有返回文件编号，请先核对目录")
        return safe(value)
      }
      let session
      if(!record){
        const owner=check(await this.identity(),"OneDrive 账号无法核对")
        url.pathname=url.pathname.replace(/\/content$/,"/createUploadSession")
        const r=await this.request(url,{method:"POST",headers:{...headers,"content-type":"application/json"},body:JSON.stringify({item:{"@microsoft.graph.conflictBehavior":"fail",name:req.input.params.fileName}})})
        session=await r.json()
        record={id:randomUUID(),owner,state:"paused",url:destination(session.uploadUrl).href,source,sha256,path:req.path,total:s.size,bytes:0,expires:session.expirationDateTime}
        check(await this.cache.save(transferKey(record.id),record),"无法保存续传记录，未上传文件内容")
      }else{
        check(record.state==="paused"&&record.total===s.size&&record.sha256===sha256,"续传记录无效")
        const current=await this.request(destination(record.url))
        session=await current.json()
        const next=session.nextExpectedRanges?.[0]
        check(/^\d+-$/.test(next),"未找到连续的续传区间，请先核对文件")
        record.bytes=Number.parseInt(next,10)
        check(record.bytes>=0&&record.bytes<s.size,"续传位置无效")
      }
      try{
        while(record.bytes<s.size){
          const at=record.bytes
          // Compare each source block again just before dispatch.
          const index=Math.floor(at/partSize)
          const block=await part(f,s.size,index*partSize)
          check(fingerprint(block)===sums[index],"源文件发生变化")
          const chunk=block.subarray(at%partSize)
          const end=at+chunk.length
          check(end===s.size||chunk.length%(320*1024)===0,"非标准分片，请重新检查会话")
          const response=await this.request(destination(record.url),{method:"PUT",headers:{"content-range":"bytes "+at+"-"+(end-1)+"/"+s.size,"content-length":String(chunk.length)},body:chunk})
          const receipt=await response.json()
          if(receipt.id){
            check(end===s.size,"回执长度不一致")
            record.state="completed";record.item=receipt.id;record.bytes=end
            delete record.url;delete record.source;delete record.sha256
            await this.cache.save(transferKey(record.id),record)
            return summary(record)
          }
          check(response.status===202&&end<s.size&&receipt.nextExpectedRanges?.[0]===end+"-","服务端未确认连续分片")
          record.bytes=end;record.expires=receipt.expirationDateTime||record.expires
          check(await this.cache.save(transferKey(record.id),record),"无法保存续传记录")
        }
      }catch{
        return {...summary(record),notice:"传输未确认，请先核对云端文件，再使用 resume "+record.id}
      }
    }finally{await f.close()}
  }
  async stored(id,resume=false){
    check(/^[a-f0-9-]{36}$/.test(id),"transfers ID")
    const r=check((await this.cache.read(transferKey(id)))?.value,"续传记录不存在")
    check(r.id===id,"续传记录不匹配")
    if(!resume||r.state==="completed")return summary(r)
    check(r.owner&&r.owner===await this.identity(),"OneDrive 账号已变化，已停止续传")
    return this.upload({path:r.path,input:{source:r.source,sha256:r.sha256}},"",r)
  }
}
