import {basename,extname,resolve,join,relative} from "node:path"
import {lstat,readdir} from "node:fs/promises"
import {check,clean,digest,UserError} from "./providers.mjs"
import {advanced,header,nth,color,output,select} from "./common.mjs"

export const accounts=["main","second","onedrive","quark"]
const labels=["Google Drive · main","Google Drive · second","OneDrive · personal","夸克网盘"]
const hints="home ls cd up pwd root workspace open info cat search next prev all sync mkdir touch rename mv cp trash restore rm star unstar upload download export transfers resume share permissions saveas tools schema call todo help".split(" ")
const guide=[
  "x_drive  /  X_WORK β      -w 1|2|3|4    --offline    --json",
  "  1 Google main   2 Google second   3 OneDrive   4 夸克",
  "  ls · pwd · cd N|NAME|..|/ · workspace · open N · info N",
  "  search WORD · next · prev · all · sync · home",
  "  drafts  查看未确认的重命名和目录操作 · 重试前先核对网盘",
  "  mkdir NAME · rename N NAME · mv N FOLDER · cp N FOLDER [NAME]",
  "  upload PATH [NAME] · download N PATH · export N PATH",
  "  transfers ID · resume ID (Google / OneDrive) · permissions N",
  "  Google   touch NAME · star N · unstar N · trash N --apply · restore N",
  "  Google   share N EMAIL --apply (只读)",
  "  Google   rm N --apply (移入回收站) · rm N --permanent --apply",
  "  OneDrive rm N --apply · share N --apply (匿名查看链接)",
  "  夸克     saveas URL --apply · transfers · upload 文件或目录",
  "  todo N [标题] · tools [筛选] · schema NAME · call NAME @file.json",
  "  --dry-run 预览 · --apply 确认删除、分享及高级写入"
].join("\n")
const folderMIME="application/vnd.google-apps.folder"
const mime={".md":"text/markdown",".txt":"text/plain",".json":"application/json",".csv":"text/csv",".pdf":"application/pdf",".zip":"application/zip",".png":"image/png",".jpg":"image/jpeg",".docx":"application/vnd.openxmlformats-officedocument.wordprocessingml.document",".xlsx":"application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",".pptx":"application/vnd.openxmlformats-officedocument.presentationml.presentation",".html":"text/html",".svg":"image/svg+xml"}
const gfields="id,name,mimeType,parents,modifiedTime,size,starred,webViewLink,trashed"
const ofields="id,name,size,folder,file,parentReference,lastModifiedDateTime,webUrl,remoteItem"
const esc=s=>String(s).replaceAll("\\","\\\\").replaceAll("'","\\'")
const sizeLabel=n=>n>=1<<30?(n/(1<<30)).toFixed(1)+"G":n>=1<<20?(n/(1<<20)).toFixed(1)+"M":n>=1024?Math.round(n/1024)+"K":n+"B"
const dirName=s=>check(s&&s.length<=250&&!/[\\/\x00-\x1F]/.test(s)&&s!=="."&&s!=="..","文件名无效")&&s
export function asEntry(account,v){
  const q=account==="quark",o=account==="onedrive"
  const id=String(q?v.fid:v.id),name=clean(q?v.filename:v.name)
  check(id&&id!=="undefined"&&name,"无效的文件标识")
  const folder=q?String(v.file_type)==="0":o?!!v.folder:v.mimeType===folderMIME
  const parent=q?v.parent_fid:o?v.parentReference?.id:v.parents?.[0]
  const link=o?v.webUrl:v.webViewLink
  const trusted=/^https:\/\/(?:drive\.google\.com|docs\.google\.com|onedrive\.live\.com|1drv\.ms)\//.test(link||"")?link:""
  return {id,name,title:name,folder,parent,size:Number(v.size)||0,mime:v.mimeType,raw:v,origin:{App:"drive",Space:account,Item:id,URL:trusted}}
}
function token(link){
  if(!link)return ""
  const url=new URL(link)
  check(url.protocol==="https:"&&url.hostname==="graph.microsoft.com","OneDrive 分页地址无效")
  const key=url.searchParams.get("$skiptoken")||url.searchParams.get("$skipToken")
  if(key)return {key:"$skiptoken",value:key}
  if(url.searchParams.has("$skip"))return {key:"$skip",value:Number(url.searchParams.get("$skip"))}
  throw new UserError("OneDrive 未提供下一页标识")
}
async function manifest(root){
  const out=[]
  async function visit(dir){
    for(const f of await readdir(dir,{withFileTypes:true})){
      check(!f.isSymbolicLink(),"目录含链接，未上传")
      const path=join(dir,f.name)
      if(f.isDirectory())await visit(path)
      else if(f.isFile()){
        check(out.length<5000,"目录超过 5000 个文件")
        out.push({path:relative(root,path).replaceAll("\\","/"),sha256:await digest(path)})
      }
    }
  }
  await visit(root);check(out.length,"不能上传空目录");return out
}
export class Drive{
  constructor(api,cache,opts={}){
    Object.assign(this,{api,cache,scope:"drive",account:"",rows:[],stack:[],pages:[],page:0,hints,query:"",trashed:false,...opts})
    if(this.account)this.reset(this.account)
  }
  get g(){return ["main","second"].includes(this.account)}
  get o(){return this.account==="onedrive"}
  get here(){return this.stack.at(-1)?.id||(this.account==="quark"?"0":"root")}
  get path(){return "/"+this.stack.map(s=>s.name).join("/")}
  get prompt(){return "x_drive "+(this.account?this.account+" "+this.path:"~")}
  reset(account){check(accounts.includes(account),"选择 1 / 2 / 3 / 4");this.account=account;this.stack=[];this.rows=[];this.pages=[];this.page=0;this.query="";this.trashed=false}
  home(){
    this.account="";this.rows=[];this.stack=[];this.pages=[]
    return output(this,accounts.map((v,i)=>({slot:i+1,account:v,name:labels[i]})),[header(this,"x_drive β · 选择网盘"),...labels.map((s,i)=>"  "+color(this,["38;5;81","38;5;147","38;5;111","38;5;221"][i],String(i+1)+"  "+s)),"  1–4 选择  ·  ls  ·  workspace  ·  help"].join("\n"))
  }
  async fetchPage(cursor=""){
    const account=this.account
    const key=["browse",account,this.here,this.query,this.trashed,cursor]
    if(this.offline){
      const data=check(await this.cache.read(key),"没有这个目录的离线缓存")
      return {...data.value,status:"offline "+new Date(data.updated).toLocaleString()}
    }
    let items,next="",note="",artifacts=[]
    const call=(name,input)=>this.api.call(account,name,input)
    if(this.g){
      const params={pageSize:100,fields:"nextPageToken,incompleteSearch,files("+gfields+")",orderBy:"folder,name_natural",
        q:(this.trashed?"trashed=true":"trashed=false")+(this.query?" and name contains '"+esc(this.query)+"'":this.trashed?"":" and '"+esc(this.here)+"' in parents")}
      if(cursor)params.pageToken=cursor
      const d=await call("drive_files_list",{params})
      items=d.files;next=d.nextPageToken||""
      if(d.incompleteSearch)note="部分结果 · Drive 未完成全部检索"
    }else if(this.o){
      const query={$top:100,$select:ofields}
      if(cursor)query[cursor.key]=cursor.value
      const name=this.query?"search":this.here==="root"?"root_list":"children_list"
      const input={query}
      if(this.query)input.params={search:this.query}
      else if(this.here!=="root")input.params={itemId:this.here}
      const d=await call("graph_drive_"+name,input)
      items=d.value;next=token(d["@odata.nextLink"])
    }else{
      const r=this.query?await call("quark_search",{keyword:this.query,parentFid:this.here,size:100}):await call("quark_browse",{parentFid:this.here,all:true})
      const d=r.data
      items=d.file_list??d.list??d.files??d.items??(Array.isArray(d)?d:null)
      if(!items&&d.total===0)items=[]
      note=r.notice||"";artifacts=r.artifacts||[]
      if(d.hasMore||d.has_more||Number(d.total)>items?.length)note+="  ·  部分结果，详见返回文件"
    }
    check(Array.isArray(items),"不能识别列表数据，使用 call 查看原始响应")
    const res={items:items.map(v=>asEntry(account,v)),next,note,artifacts,status:this.demo?"DEMO":"live"}
    if(!await this.cache.save(key,res))res.status+=" · 缓存不可用"
    return res
  }
  show(p){
    this.rows=p.items
    const folder=this.trashed?"回收站":this.query?"搜索 "+clean(this.query):this.path
    const lines=[header(this,labels[accounts.indexOf(this.account)]+"  "+folder+"  ·  "+p.items.length+"  ·  "+p.status)]
    for(const [i,r] of p.items.entries()){
      const label=r.folder?color(this,"1;38;5;81","dir "):color(this,"38;5;246",sizeLabel(r.size).padStart(5))
      lines.push("  "+nth(i)+"  "+label+"  "+color(this,r.folder?"1;38;5;117":"38;5;253",r.name)+(r.raw.starred?" ★":""))
    }
    if(!p.items.length)lines.push("  目录为空")
    if(p.note)lines.push("  "+clean(p.note))
    for(const a of p.artifacts||[])if(a.data?.file_path)lines.push("  "+clean(a.data.file_path))
    lines.push("  "+(this.page?"prev · ":"")+(p.next?"next · all · ":"")+"cd N · info N · download N PATH · todo N")
    return output(this,{files:p.items.map(r=>r.raw),next:p.next||null,notice:p.note,artifacts:p.artifacts,source:p.status},lines.join("\n"))
  }
  async list(query="",trash=false){
    this.rows=[];this.query=query;this.trashed=trash;this.page=0;this.pages=[]
    const first=await this.fetchPage()
    this.pages=[first]
    return this.show(first)
  }
  async walk(direction){
    check(this.pages.length,"先用 ls 列出文件")
    if(direction==="prev"){check(this.page>0,"已经是第一页");return this.show(this.pages[--this.page])}
    let last=this.pages[this.page]
    if(direction==="next")check(last.next,"没有下一页")
    while(last.next){
      if(!this.pages[this.page+1]){
        check(this.page<499,"结果过多，请缩小检索范围")
        const page=await this.fetchPage(last.next)
        check(!page.next||!this.pages.some(v=>JSON.stringify(v.next)===JSON.stringify(page.next)),"分页标识重复")
        this.pages.push(page)
      }
      last=this.pages[++this.page]
      if(direction==="next")return this.show(last)
    }
    return this.show({...last,items:this.pages.flatMap(v=>v.items)})
  }
  pick(ref){
    if(/^[0-9]+$/.test(ref))return select(this.rows,ref,"文件")
    const hits=this.rows.filter(r=>r.id===ref||r.name===ref)
    check(hits.length===1,"名称不唯一或不在当前页，请按编号选择")
    return hits[0]
  }
  folder(ref){
    if(!ref||ref===".")return this.here
    if(ref==="/")return this.account==="quark"?"0":"root"
    if(ref==="..")return this.stack.at(-2)?.id||(this.account==="quark"?"0":"root")
    if(ref.startsWith("id:")){check(/^[\w!.-]+$/.test(ref.slice(3)),"文件夹 ID 无效");return ref.slice(3)}
    const v=this.pick(ref);check(v.folder,"目标不是文件夹");return v.id
  }
  async item(r){
    if(this.offline||(!this.g&&!this.o))return r.raw
    const info=this.g?await this.api.call(this.account,"drive_files_get",{params:{fileId:r.id,fields:gfields}}):await this.api.call(this.account,"graph_drive_item_get",{params:{itemId:r.id},query:{$select:ofields}})
    check(info.id===r.id,"文件标识不匹配")
    return info
  }
  async changeFolder(arg){
    const prev=this.stack.slice()
    if(arg===".."||arg==="up")this.stack.pop()
    else if(arg==="/"||arg==="~")this.stack=[]
    else if(arg==="@workspace")this.stack=[{id:await this.api.anchor(this.account),name:"workspace"}]
    else{
      const f=this.pick(arg)
      if(!f.folder)return output(this,await this.item(f))
      this.stack.push({id:f.id,name:f.name})
    }
    try{return await this.list()}catch(e){this.stack=prev;throw e}
  }
  async run(cmd,args,opt){
    if(["help","--help","-h"].includes(cmd))return {text:guide}
    if(["tools","schema","call"].includes(cmd))return advanced(this,cmd,args,opt)
    if(cmd==="home"||cmd==="accounts"||cmd==="start"&&!this.account)return this.home()
    if(["use","account","switch"].includes(cmd)||/^[1-4]$/.test(cmd)){
      const a=/^\d$/.test(cmd)?cmd:args[0]
      this.reset(accounts[Number(a)-1]||a)
      return this.list()
    }
    check(this.account,"请先选择 1 / 2 / 3 / 4")
    if(["ls","list","start"].includes(cmd))return this.list()
    if(cmd==="sync"||cmd==="refresh")return this.list(this.query,this.trashed)
    if(cmd==="pwd")return output(this,{account:this.account,path:this.path,id:this.here},this.account+" "+this.path+"   "+this.here)
    if(cmd==="root")return this.changeFolder("/")
    if(cmd==="workspace")return this.changeFolder("@workspace")
    if(cmd==="up"||cmd==="back"||cmd==="..")return this.changeFolder("..")
    if(cmd==="cd"||cmd==="open")return this.changeFolder(args.join(" "))
    if(cmd==="find"||cmd==="search")return this.list(check(args.join(" "),"search 关键词"))
    if(cmd==="next"||cmd==="prev"||cmd==="all")return this.walk(cmd)
    if(["info","stat","read","cat"].includes(cmd)){
      const r=this.pick(args.join(" "))
      if(cmd==="cat"&&!this.offline&&this.g&&r.mime==="application/vnd.google-apps.document"){
        const result=await this.api.call(this.account,"docs_documents_get",{params:{documentId:r.id}})
        return output(this,result,(result.body?.content||[]).flatMap(b=>(b.paragraph?.elements||[]).map(el=>clean(el.textRun?.content))).join("\n"))
      }
      return output(this,await this.item(r))
    }
    if(cmd==="trash"&&!args.length){check(this.g,"此处仅 Google Drive 提供回收站列表");return this.list("",true)}
    check(!this.offline,"离线模式仅可浏览已有本机列表")
    return this.operation(cmd,args,opt)
  }
  async operation(cmd,args,opt){
    const account=this.account,g=this.g,o=this.o,q=account==="quark"
    const dry=opt["--dry-run"]
    let tool,input={},confirmation=false,write=true
    const selected=()=>this.pick(args[0])
    if(o&&(cmd==="transfers"||cmd==="resume")){
      const id=check(args[0],"transfers ID · resume ID")
      if(dry||this.demo)return output(this,{account,operation:cmd,id})
      const result=await (await this.api.files()).stored(id,cmd==="resume")
      if(cmd==="resume"){this.rows=[];this.pages=[]}
      return output(this,result)
    }
    switch(cmd){
    case "mkdir":case "touch":{
      const name=dirName(args.join(" "))
      if(g){tool="drive_files_create";input={params:{fields:gfields},body:{name,parents:[this.here],mimeType:cmd==="touch"?"text/plain":folderMIME}}}
      else if(cmd==="touch")throw new UserError("使用 upload 创建文件")
      else if(o){tool="graph_drive_folder_create";input={params:{parentId:this.here},body:{name,folder:{},"@microsoft.graph.conflictBehavior":"fail"}}}
      else{tool="quark_create_folder";input={dirPath:name,parentFid:this.here}}
      break
    }
    case "rename":{
      const r=selected(),name=dirName(args.slice(1).join(" "))
      if(g){tool="drive_files_update";input={params:{fileId:r.id},body:{name}}}
      else if(o){tool="graph_drive_item_update";input={params:{itemId:r.id},body:{name}}}
      else{tool="quark_rename";input={items:[{fid:r.id,old_name:r.name,new_name:name}]}}
      break
    }
    case "copy":case "cp":case "move":case "mv":{
      const r=selected(),move=["mv","move"].includes(cmd)
      if(move)check(args[1],"mv N 目标文件夹")
      const to=this.folder(args[1])
      check(to!==r.id,"目标不能是自身")
      const name=args.length>2?dirName(args.slice(2).join(" ")):undefined
      if(g){
        if(!move){check(!r.folder,"Google API 不支持直接复制文件夹");tool="drive_files_copy";input={params:{fileId:r.id},body:{name:name||r.name,parents:[to]}}}
        else{
          check(r.parent&&r.parent!==to,"无法确定原目录或位置没有变化")
          tool="drive_files_update";input={params:{fileId:r.id,addParents:to,removeParents:r.parent},body:name?{name}:{}}
        }
      }else if(o){
        tool=move?"graph_drive_item_update":"graph_drive_item_copy"
        let dest=to
        if(to==="root"&&!dry&&!this.demo){dest=(await this.api.call(account,"graph_drive_item_get",{params:{itemId:"root"}})).id}
        input={params:{itemId:r.id},body:{parentReference:{id:dest},...name?{name}:{}}}
      }else{
        check(move&&!name,"夸克的复制通过 organize 和 organize_copy 任务执行")
        tool="quark_move";input={fids:[r.id],targetFid:to}
      }
      break
    }
    case "star":case "unstar":case "restore":case "trash":case "rm":case "delete":{
      const r=selected(),remove=["rm","delete","trash"].includes(cmd)
      confirmation=remove
      if(g){
        if(remove&&opt["--permanent"]){tool="drive_files_delete";input={params:{fileId:r.id}}}
        else{tool="drive_files_update";input={params:{fileId:r.id},body:remove||cmd==="restore"?{trashed:remove}:{starred:cmd==="star"}}}
      }else if(o&&remove){tool="graph_drive_item_delete";input={params:{itemId:r.id}}}
      else throw new UserError(q?"夸克没有通用云文件删除接口":"此操作仅适用于 Google Drive")
      break
    }
    case "upload":{
      const path=resolve(this.cwd,check(args[0],"upload PATH [NAME]"))
      const meta=await lstat(path)
      check(!meta.isSymbolicLink()&&(meta.isFile()||q&&meta.isDirectory()),"请选择普通文件或夸克上传目录")
      const name=dirName(args.slice(1).join(" ")||basename(path))
      if(q)check(name===basename(path),"夸克上传使用原文件名，请使用 rename 改名")
      const sha256=meta.isFile()?await digest(path):""
      if(g){tool="drive_files_upload";input={params:{parentId:this.here},source:path,sha256,name,mimeType:mime[extname(name).toLowerCase()]||"application/octet-stream",chunkBudget:32}}
      else if(o){tool="graph_drive_upload";input={params:{parentId:this.here,fileName:name},source:path,sha256}}
      else if(meta.isDirectory()){tool="quark_upload_directory";input={source:path,manifest:await manifest(path),parentFid:this.here}}
      else{tool="quark_upload";input={files:[{path,sha256}],parentFid:this.here}}
      break
    }
    case "export":case "download":{
      const r=selected(),path=resolve(this.cwd,check(args.slice(1).join(" "),"download N PATH"))
      if(cmd==="export")check(g,"export 仅适用于 Google 文档，请用 download")
      if(!q)check(!r.folder,"请选择文件")
      if(g&&(cmd==="export"||r.mime?.startsWith("application/vnd.google-apps."))){
        check(!r.folder,"请选择文件")
        const type=check(mime[extname(path).toLowerCase()],"请选择 .pdf、.docx、.xlsx、.pptx 等导出格式")
        if(dry||this.demo)return output(this,{operation:"export",type,path})
        return output(this,await this.api.export(account,r.id,type,path))
      }
      if(g){tool="drive_files_download";input={params:{fileId:r.id},output:path,chunkBudget:32}}
      else if(o){tool="graph_drive_download";input={params:{itemId:r.id},output:path}}
      else{tool="quark_download";input={fid:r.id,outputDir:path}}
      break
    }
    case "transfers":{
      if(g){tool="drive_transfers_status";input={transferId:check(args[0],"transfers ID")}}
      else if(q){tool=args[0]==="upload"?"quark_upload_tasks":"quark_download_tasks"}
      else throw new UserError("OneDrive 传输返回本次操作的回执")
      write=false;break
    }
    case "resume":{
      check(g,"夸克请查 schema quark_upload_resume / quark_download_resume")
      const previous=check(await this.cache.read(["transfer",account,args[0]]),"找不到续传记录")
      tool=previous.value.tool;input=previous.value.input
      check(["drive_files_upload","drive_files_download"].includes(tool),"记录无效")
      break
    }
    case "share":case "permissions":{
      const r=selected(),send=cmd==="share"
      confirmation=send;write=send
      if(g){
        tool=send?"drive_permissions_create":"drive_permissions_list"
        input={params:{fileId:r.id}}
        if(send)input.body={type:"user",role:"reader",emailAddress:check(args[1],"share N EMAIL --apply")}
      }else if(o){
        tool=send?"graph_drive_create_link":"graph_drive_permissions_list";input={params:{itemId:r.id}}
        if(send)input.body={type:"view",scope:"anonymous"}
      }else{
        check(send,"夸克没有逐人权限列表")
        tool="quark_share";input={fids:[r.id],urlType:1,expiredType:2}
      }
      break
    }
    case "saveas":{
      check(q,"saveas 用于夸克分享转存");tool="quark_saveas";input={url:check(args[0],"saveas URL"),saveAll:true,toParentFid:this.here}
      confirmation=true;break
    }
    default:throw new UserError("未知网盘命令 · help")
    }
    if(dry)return output(this,{account,tool,input})
    if(confirmation)check(opt["--apply"],"确认 "+tool+" 目标后附加 --apply")
    const result=await this.api.call(account,tool,input)
    if(g&&result?.transferId&&result.state==="paused"){
      const saved=await this.cache.save(["transfer",account,result.transferId],{tool,input:{...input,transferId:result.transferId,checkpoint:result.checkpoint}})
      if(!saved)result.localCheckpoint="not saved"
    }
    if(write){this.rows=[];this.pages=[]}
    const value=result?.accepted?{state:"accepted · 等待服务端完成",...result}:result
    return {...output(this,value),changed:write}
  }
}
