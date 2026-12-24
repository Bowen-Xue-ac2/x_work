import test from "node:test"
import assert from "node:assert/strict"
import {mkdtemp,writeFile,readFile,unlink,rmdir} from "node:fs/promises"
import {join} from "node:path"
import {tmpdir} from "node:os"
import {createHash} from "node:crypto"
import {OneDriveFiles,destination} from "./onedrive.mjs"
import {Cache} from "./cache.mjs"

const hash=b=>createHash("sha256").update(b).digest("hex")
async function file(t){
  const dir=await mkdtemp(join(tmpdir(),"x-drive-test-"))
  const path=join(dir,"example 中文.bin")
  t.after(async()=>{await unlink(path).catch(()=>{});await rmdir(dir)})
  return path
}
test("reject foreign transfer hosts",()=>{
  assert.throws(()=>destination("http://example.1drv.com/upload"))
  assert.throws(()=>destination("https://example.1drv.com.other.invalid/upload"))
  assert.throws(()=>destination("https://name:password@onedrive.live.com/upload"))
  assert.throws(()=>destination("https://example.invalid"))
})
test("stream download without forwarding Graph credentials or replacing output",async t=>{
  const output=await file(t),sent=[]
  const send=async(u,o)=>{
    sent.push([String(u),o])
    if(sent.length===1)return new Response(null,{status:302,headers:{location:"https://storage.1drv.com/content"}})
    return new Response(Buffer.from("hello"),{headers:{"content-length":"5"}})
  }
  const f=new OneDriveFiles({send,cache:new Cache(true)})
  const req={path:"/me/drive/items/a/content",input:{output}}
  const result=await f.download(req,"mock")
  assert.equal(result.bytes,5);assert.equal(result.sha256,hash("hello"))
  assert.equal((await readFile(output)).toString(),"hello")
  assert.equal(sent[0][1].headers.authorization,"Bearer mock")
  assert.ok(!sent[1][1].headers)
  await assert.rejects(f.download(req,"mock"))
  assert.equal(sent.length,2)
})
test("failed download leaves no partial output",async t=>{
  const output=await file(t)
  const send=async()=>new Response("hi",{headers:{"content-length":"4"}})
  const f=new OneDriveFiles({send,cache:new Cache(true)})
  await assert.rejects(f.download({path:"/me/drive/items/a/content",input:{output}},"mock"))
  await assert.rejects(readFile(output),{code:"ENOENT"})
})
test("large upload resumes at the server's offset with the same account, exactly once",async t=>{
  const source=await file(t),len=6*1024*1024,split=5*1024*1024
  const buf=Buffer.alloc(len,23);await writeFile(source,buf)
  const sent=[]
  let fail=true,account="personal"
  const send=async(u,o)=>{
    sent.push([String(u),o])
    if(o.method==="POST")return Response.json({uploadUrl:"https://storage.1drv.com/upload?session=fake"})
    if(o.method==="PUT"&&o.body.length===split)return Response.json({nextExpectedRanges:[split+"-"]},{status:202})
    if(o.method==="PUT"){
      if(fail)throw new Error("network down")
      return Response.json({id:"abc"},{status:201})
    }
    return Response.json({nextExpectedRanges:[split+"-"]})
  }
  const f=new OneDriveFiles({send,cache:new Cache(true),identity:async()=>account})
  const req={path:"/me/drive/root:/A%20B.md:/content",input:{source,sha256:hash(buf),params:{fileName:"A B.md"}}}
  const paused=await f.upload(req,"mock")
  assert.equal(paused.state,"paused");assert.equal(paused.bytes,split)
  assert.ok(!JSON.stringify(paused).includes("session"))
  assert.match(sent[0][0],/A%20B.md:\/createUploadSession$/)
  assert.equal(sent[0][1].headers.authorization,"Bearer mock")
  assert.equal(sent[1][1].headers["content-range"],"bytes 0-"+(split-1)+"/"+len)
  account="other"
  await assert.rejects(f.stored(paused.transferId,true),/账号/)
  account="personal";fail=false
  const result=await f.stored(paused.transferId,true)
  assert.equal(result.id,"abc");assert.equal(result.bytes,len)
  assert.equal(result.state,"completed")
  assert.equal(sent.at(-1)[1].body.length,len-split)
  assert.ok(sent.slice(1).every(([,o])=>!o.headers?.authorization))
  const count=sent.length
  await f.stored(paused.transferId,true)
  assert.equal(sent.length,count)
})
test("small upload verifies the file before dispatch, handles empty files",async t=>{
  const source=await file(t)
  await writeFile(source,"")
  const requests=[]
  const f=new OneDriveFiles({send:async(u,o)=>{
    requests.push(o)
    assert.equal(u.searchParams.get("@microsoft.graph.conflictBehavior"),"fail")
    return Response.json({id:"abc","@microsoft.graph.downloadUrl":"hidden"})
  }})
  const req={path:"/me/drive/root:/empty:/content",input:{source,sha256:hash("wrong")}}
  await assert.rejects(f.upload(req,"mock"))
  req.input.sha256=hash("")
  assert.deepEqual(await f.upload(req,"mock"),{id:"abc"})
  assert.equal(requests.length,1)
})
