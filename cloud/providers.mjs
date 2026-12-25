// X_WORK's account and transport boundary. Only typed provider requests cross
// this boundary. Request data travels on the parent application's pipes.
import {readFile, writeFile, mkdir, link, unlink,open} from "node:fs/promises"
import {randomUUID} from "node:crypto"
import {createReadStream} from "node:fs"
import {createHash} from "node:crypto"
import {createRequire} from "node:module"
import {join, dirname, resolve} from "node:path"
import {fileURLToPath, pathToFileURL} from "node:url"
import {execFile} from "node:child_process"
const here=dirname(fileURLToPath(import.meta.url))
const local=join(process.env.LOCALAPPDATA || process.cwd(),"X_work","cloud")
export class UserError extends Error {}
export function check(value,message){if(!value)throw new UserError(message);return value}
export const clean=x=>String(x??"").replace(/[\u0000-\u001f\u007f-\u009f\u202a-\u202e\u2066-\u2069]/g," ").trim()
export function safe(x){
  if(Array.isArray(x))return x.map(safe)
  if(x&&typeof x==="object")return Object.fromEntries(Object.entries(x).filter(([k])=>!/(?:access_?token|refresh_?token|id_?token|client_?secret|authorization|cookie|password|auth_code|downloadUrl|uploadUrl|sessionUrl|^secret$|^credentials$)/i.test(k)).map(([k,v])=>[k,safe(v)]))
  return x
}
export function problem(e){
  if(e instanceof UserError)return e.message
  const message=String(e?.code||e?.message||"")
  if(/^(?:AUTH_REQUIRED|AUTH_UNAVAILABLE|CONSENT_REQUIRED|SCOPE_REQUIRED|ACCOUNT_NOT_SUPPORTED|PROFILE_UNAVAILABLE|SOURCE_CHANGED|INVALID_INPUT|INVALID_PATH|PROTECTED_PATH|SOURCE_UNREADABLE|FILE_MISSING_OR_TOO_LARGE|TRANSFER_INPUT_MISMATCH|STALE_CHECKPOINT|INVALID_ACCOUNT|UNSUPPORTED_FILE_TYPE|MISSING_PARAMETER|INVALID_SESSION|GOOGLE_API_ERROR|QUARK_TIMEOUT|QUARK_UNAVAILABLE|QUARK_PROCESS_FAILED|TIMEOUT|RATE_LIMITED|EEXIST|ENOENT|EACCES|ENOSPC|ERR_MODULE_NOT_FOUND|GRAPH_[A-Z0-9_]+)$/.test(message))return message
  if(e?.name==="AbortError"||e?.name==="TimeoutError")return "连接超时，请先检查实际状态"
  return "接口调用失败，检查账号、权限及参数。未自动重试"
}
export async function digest(file){
  const hash=createHash("sha256")
  for await(const chunk of createReadStream(file))hash.update(chunk)
  return hash.digest("hex")
}
// Only publish a complete, flushed export and never overwrite a file that
// appeared while the download was in progress.
export async function saveExport(file,bytes){
  const tmp=join(dirname(file),"."+randomUUID()+".part")
  const handle=await open(tmp,"wx",0o600)
  try{
    try{await handle.writeFile(bytes);await handle.sync()}finally{await handle.close()}
    await link(tmp,file)
  }finally{await unlink(tmp).catch(()=>{})}
}
export async function loadConfig(){
  let cfg={}
  try{cfg=JSON.parse(await readFile(join(here,"accounts.json"),"utf8"))}catch(e){if(e.code!=="ENOENT")throw new UserError("invalid local accounts.json")}
  const gate=resolve(here,"..","..")
  return {base:cfg.base||join(gate,"personal_agent"),google:cfg.google||join(gate,"WSMonitorTopology")}
}
const get=(root,path)=>import(pathToFileURL(join(root,"src",path)).href)
const canonical=name=>name.replace(/^ms_drive_(get|root_list|children_list|item_get)$/,"graph_drive_$1")
const providerOf=name=>name.startsWith("calendar_")?"calendar":name.startsWith("quark_")?"quark":/^(?:(?:graph|ms)_drive_|office_|desktop_)/.test(name)?"onedrive":"google"
function ns(account){return account==="main"||account==="second"?"google":account}
export class Providers {
  constructor(config){this.config=config;this.modules={};this.cached=new Map()}
  async modulesFor(type){
    const kind=type==="calendar"?"google":type
    if(this.modules[kind])return this.modules[kind]
    const root=kind==="google"?this.config.google:this.config.base
    let api,tools
    if(kind==="google"){
      api=await get(root,"workspace.js")
      tools=(await get(root,"registry.js")).tools.filter(t=>/^(?:calendar|drive|docs|sheets|slides)_/.test(t.name))
    }else if(kind==="onedrive"){
      api=await get(root,"microsoft/full-stack.js")
      tools=api.fullTools.filter(t=>/^(?:graph_drive_|office_|desktop_)/.test(t.name))
    }else if(kind==="quark"){
      api=await get(root,"quark/client.js")
      tools=api.quarkTools
    }else throw new UserError("unknown provider")
    const value={kind,api,root,tools}
    this.modules[kind]=value
    return value
  }
  async catalog(scope){
    const sections=scope==="calendar"?["calendar"]:["google","onedrive","quark"]
    const list=[]
    for(const n of sections){
      const {tools}=await this.modulesFor(n)
      for(const t of tools)if(providerOf(t.name)===n)list.push({name:t.name,provider:n,write:!!(t.mutating||t.localWrite||["quark_subscribe_vip","graph_drive_download","drive_files_download"].includes(t.name))})
    }
    if(scope==="drive")for(const alias of ["ms_drive_get","ms_drive_root_list","ms_drive_children_list","ms_drive_item_get"]){
      if(list.some(t=>t.name===canonical(alias)))list.push({name:alias,provider:"onedrive",write:false})
    }
    return list
  }
  async schema(scope,name){
    name=canonical(name)
    check((await this.catalog(scope)).some(t=>t.name===name),"接口不在当前应用")
    const {tools,root,kind}=await this.modulesFor(providerOf(name))
    const t=tools.find(t=>t.name===name)
    if(kind==="google"){
      if(t.inputSchema)return t.inputSchema
      return {command:t.name,required:t.required,params:t.schema?.parameters||{},body:t.schema?.request||t.schema?.requestBody||"JSON object for writes"}
    }
    const {zodToJsonSchema}=createRequire(join(root,"package.json"))("zod-to-json-schema")
    return zodToJsonSchema(t.schema,{$refStrategy:"none"})
  }
  async anchor(account){
    const cfg=JSON.parse(await readFile(join(account==="second"?this.config.google:this.config.base,"config","cloud-workspaces.json"),"utf8"))
    const key=account==="second"?cfg.googleAccounts?.second:cfg[ns(account)]
    return check(key?.workspaceId,"此账号未设置快捷目录")
  }
  async call(account,name,input={}){
    name=canonical(name)
    const p=providerOf(name)
    check(ns(account)===(p==="calendar"?"google":p),"账号与服务不匹配")
    const module=await this.modulesFor(p)
    const tool=module.tools.find(t=>t.name===name)
    check(tool,"unknown provider command")
    if(module.kind==="google")return this.google(account,module,tool,input)
    if(module.kind==="onedrive")return this.microsoft(module,tool,input)
    return this.quark(module,tool,input)
  }
  async calendarAuth(){
    if(!this.auth){
      const {CalendarAuth}=await import("./oauth.mjs")
      this.auth=new CalendarAuth((await this.modulesFor("google")).api)
    }
    return this.auth
  }
  async google(account,{api,root},tool,input){
    const run=args=>api.runGws(args,{account,timeout:90000})
    const args=api.buildArgs(tool.name,input)
    if(tool.service==="calendar"){
      const auth=await this.calendarAuth()
      const token=await auth.authorization(account)
      if(token)return auth.request(token,tool,input)
    }
    if(tool.resource==="media"){
      const {TransferEngine}=await get(root,"google/media.js")
      const {TransferStore,accessToken,request}=await get(root,"google/runtime.js")
      const media=new TransferEngine({store:new TransferStore(join(local,"transfers",account)),token:()=>accessToken(run),request})
      const res=await media.call(tool.name,input)
      delete res.continuation
      return safe(res)
    }
    const result=await run(args)
    if(result.code!==0){
      const info=String(result.stderr)+String(result.stdout)
      if(/insufficientPermissions|insufficient authentication scopes|ACCESS_TOKEN_SCOPE_INSUFFICIENT/i.test(info))throw new UserError("Google "+account+" · 403 · 当前授权缺少 "+tool.service+" 权限"+(tool.service==="calendar"?" · x_cal --account "+account+" login --apply":""))
      if(/invalid_grant|unauthenticated|login required|auth required/i.test(info))throw new UserError("Google "+account+" · 需要重新登录")
      const code=info.match(/(?:status|code)["': ]+([45]\d\d)\b/i)?.[1]
      throw new UserError("Google "+account+" · "+(code||"request failed")+" · "+tool.name)
    }
    if(!result.stdout.trim())return {completed:true}
    try{return safe(JSON.parse(result.stdout))}catch{throw new UserError("使用 export 文件编号 路径 导出二进制内容")}
  }
  async export(account,id,mime,file){
    const {api,root}=await this.modulesFor("google")
    const {accessToken}=await get(root,"google/runtime.js")
    const token=await accessToken(args=>api.runGws(args,{account}))
    const u=new URL("https://www.googleapis.com/drive/v3/files/"+encodeURIComponent(id)+"/export")
    u.searchParams.set("mimeType",mime)
    const r=await fetch(u,{headers:{Authorization:"Bearer "+token},redirect:"error",signal:AbortSignal.timeout(90000)})
    check(r.ok,"Drive export HTTP "+r.status)
    const b=Buffer.from(await r.arrayBuffer())
    const size=r.headers.get("content-length")
    check(size===null||r.headers.has("content-encoding")||Number(size)===b.length,"Drive 导出不完整")
    await saveExport(file,b)
    return {output:file,bytes:b.length}
  }
  async files(){
    if(!this.oneDrive){
      const {OneDriveFiles}=await import("./onedrive.mjs")
      this.oneDrive=new OneDriveFiles({identity:async()=>check((await this.call("onedrive","graph_drive_get",{query:{$select:"id"}})).id,"OneDrive 账号无法核对")})
    }
    return this.oneDrive
  }
  async microsoft({api,root},tool,input){
    if(tool.backend==="graph"){
      check(!input.profile||input.profile==="personal","请选择当前 OneDrive 账号")
      const req=api.prepare(tool.name,{...input,profile:"personal"})
      if(req.path==="/me/drive/items/root"||req.path.startsWith("/me/drive/items/root/")||req.path.startsWith("/me/drive/items/root:")){
        req.path=req.path.replace("/me/drive/items/root","/me/drive/root")
      }
      const graph=await get(root,"microsoft/graph.js")
      const auth=await graph.authCommand("token","personal",req.scope)
      if(req.transfer==="upload"||req.transfer==="download")return (await this.files())[req.transfer](req,auth.accessToken)
      return safe(await api.graphTransport(req,auth))
    }
    const v=tool.schema.parse(input)
    const {python}=await get(root,"microsoft/graph.js")
    let child
    const result=new Promise((resolve,reject)=>{
      child=execFile(python,[join(root,"src","microsoft","office.py")],{cwd:root,timeout:90000,maxBuffer:9<<20,windowsHide:true,env:{...process.env,PYTHONUTF8:"1",PYTHONDONTWRITEBYTECODE:"1"}},(e,out)=>{
        try{const r=JSON.parse(out);r.ok?resolve(r.data):reject(new UserError("Office · 操作未完成"))}catch{reject(new UserError("Office · 状态未知"))}
      })
    })
    child.stdin.end(JSON.stringify({tool:tool.name,input:v}))
    return safe(await result)
  }
  async quark({api},tool,input){
    const args=api.buildQuarkArgs(tool.name,input)
    await api.validateQuarkFiles(tool.name,input)
    const plans=[]
    if(tool.name==="quark_rename")plans.push({schema_version:1,items:input.items})
    if(tool.name==="quark_file_organize_check")plans.push(...input.proposals)
    if(tool.name==="quark_file_organize_apply")plans.push(input.proposal)
    let k=0
    for(let i=0;i<args.length;i++)if(["--items-file","--proposal-file"].includes(args[i])){
      const file=args[++i],data=JSON.stringify(plans[k++])
      await mkdir(dirname(file),{recursive:true})
      try{await writeFile(file,data,{flag:"wx",mode:0o600})}catch(e){if(e.code!=="EEXIST"||await readFile(file,"utf8")!==data)throw e}
    }
    const r=api.parseQuarkOutput((await api.official(args)).stdout)
    if(!r.result||r.result.code!==0){
      const code=Number(r.result?.code)
      throw new UserError("Quark · "+(code===-104?"当前运行环境不支持此命令":Number.isFinite(code)?code:"未确认回执")+(r.result?.notice?.text?" · "+clean(r.result.notice.text):""))
    }
    const data=r.result.data??{}
    if(tool.name==="quark_browse"&&!Array.isArray(data.file_list)&&(data.file_path||r.artifacts?.length)){
      data.file_list=await api.completeBrowseRows({ok:true,...r})
    }
    return safe({data,artifacts:r.artifacts,notice:r.result.notice?.text})
  }
}
