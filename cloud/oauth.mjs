// Optional calendar-only grant. The existing Drive client and its login are
// left intact. Only the account-bound refresh grant survives this process.
import {createHash,randomBytes} from "node:crypto"
import {createServer} from "node:http"
import {execFile} from "node:child_process"
import {readFile} from "node:fs/promises"
import {join} from "node:path"
import {once} from "node:events"
import {Cache} from "./cache.mjs"
import {check,UserError,safe} from "./providers.mjs"
const base="https://www.googleapis.com/calendar/v3/"
const scope="https://www.googleapis.com/auth/calendar"
const key=a=>["calendar-oauth-v1",a]
const hash=v=>createHash("sha256").update(v).digest("base64url")
const uid=(email,id)=>hash(email.trim().toLowerCase()+"\0"+id)
const random=()=>randomBytes(40).toString("base64url")
function openBrowser(url,onError){
  execFile(join(process.env.SystemRoot,"System32","rundll32.exe"),["url.dll,FileProtocolHandler",url],{windowsHide:true,timeout:30000},e=>{if(e)onError(new UserError("无法打开本机浏览器"))})
}
export async function authorize(client,launch=openBrowser){
  const verifier=random(),state=random()
  const server=createServer()
  server.listen(0,"127.0.0.1")
  await once(server,"listening")
  const host="127.0.0.1:"+server.address().port,redirect="http://"+host
  let timer
  try{
    const code=await new Promise((resolve,reject)=>{
      timer=setTimeout(()=>reject(new UserError("Google 登录超时")),180000)
      server.on("request",(req,res)=>{
        const finish=(code,msg)=>{res.writeHead(code,{"Content-Type":"text/plain; charset=utf-8","Cache-Control":"no-store","Referrer-Policy":"no-referrer","Content-Security-Policy":"default-src 'none'"});res.end(msg)}
        let url
        try{url=new URL(req.url||"/",redirect)}catch{finish(400,"无效请求");return}
        if(req.method!=="GET"||req.headers.host!==host||url.origin!==redirect||url.pathname!=="/"||url.searchParams.get("state")!==state){
          finish(400,"无效请求");return
        }
        const token=url.searchParams.get("code")
        if(!token||url.searchParams.has("error")){
          finish(400,"已取消授权");reject(new UserError("Google 登录未完成"));return
        }
        finish(200,"已返回 x_cal，请在终端查看账号核验结果。")
        resolve(token)
      })
      const url=new URL("https://accounts.google.com/o/oauth2/v2/auth")
      url.search=new URLSearchParams({client_id:client.client_id,redirect_uri:redirect,response_type:"code",scope:"openid email "+scope,access_type:"offline",prompt:"select_account consent",state,code_challenge:hash(verifier),code_challenge_method:"S256"})
      launch(url.href,reject)
    })
    return {code,code_verifier:verifier,redirect_uri:redirect,grant_type:"authorization_code"}
  }finally{clearTimeout(timer);server.close();server.closeAllConnections()}
}
async function exchange(send,client,params){
  const {client_id,client_secret}=client
  const r=await send("https://oauth2.googleapis.com/token",{method:"POST",body:new URLSearchParams({...params,client_id,client_secret}),redirect:"error",signal:AbortSignal.timeout(30000)})
  check(r.ok,"Google 授权失效 · 使用 login --apply")
  const token=await r.json()
  check(token.access_token&&(!token.scope||token.scope.split(" ").includes(scope)),"Google 未授权日历")
  return token
}
export class CalendarAuth{
  constructor(api,{cache=new Cache(),send=fetch,launch=openBrowser}={}){
    this.api=api;this.cache=cache;this.send=send;this.launch=launch;this.tokens=new Map();this.checked=new Map()
  }
  async current(account){
    check(["main","second"].includes(account),"选择 Google 账号")
    const resp=await this.api.runGws(["auth","status"],{account,timeout:15000})
    check(resp.code===0,"Google 账号状态不可用")
    const status=JSON.parse(resp.stdout)
    const dir=this.api.gwsEnvironment({},account).GOOGLE_WORKSPACE_CLI_CONFIG_DIR
    const {installed}=JSON.parse(await readFile(join(dir,"client_secret.json"),"utf8"))
    check(installed?.client_id&&installed?.client_secret&&/^[^@\s]+@[^@\s]+$/.test(status.user),"没有可核验的 Google 登录")
    return {client:installed,id:uid(status.user,installed.client_id),scopes:status.scopes||[]}
  }
  async status(account){
    const {id,scopes}=await this.current(account)
    const grant=await this.cache.read(key(account))
    const calendar=grant?.value?.id===id?"x_cal":scopes.includes(scope)?"shared":"missing"
    return {account,calendar,drive:scopes.includes("https://www.googleapis.com/auth/drive"),...(calendar==="missing"?{command:"x_cal --account "+account+" login --apply"}:{})}
  }
  remember(account,t){
    this.tokens.set(account,{token:t.access_token,until:Date.now()+1000*Math.max(0,Number(t.expires_in||3600)-90)})
  }
  async login(account){
    const {client,id}=await this.current(account)
    const token=await exchange(this.send,client,await authorize(client,this.launch))
    const r=await this.send("https://openidconnect.googleapis.com/v1/userinfo",{headers:{authorization:"Bearer "+token.access_token},redirect:"error",signal:AbortSignal.timeout(15000)})
    check(r.ok,"无法确认 Google 账号")
    const profile=await r.json()
    check(profile.email_verified===true&&profile.email&&uid(profile.email,client.client_id)===id,"所选 Google 账号不匹配，未保存")
    check(token.refresh_token,"Google 未返回离线授权，未保存")
    check(await this.cache.save(key(account),{id,refresh:token.refresh_token}),"无法保护 Google 日历凭据")
    this.checked.set(account,{id,refresh:token.refresh_token});this.remember(account,token)
    return {account,calendar:"x_cal"}
  }
  async authorization(account){
    const t=this.tokens.get(account)
    if(t&&t.until>Date.now())return t.token
    if(!this.checked.has(account))this.checked.set(account,(await this.cache.read(key(account)))?.value||null)
    const grant=this.checked.get(account)
    if(!grant)return ""
    const {client,id}=await this.current(account)
    check(grant.id===id,"此 Google 账号已变化 · 使用 login --apply 重新连接")
    const token=await exchange(this.send,client,{grant_type:"refresh_token",refresh_token:grant.refresh})
    this.remember(account,token)
    return token.access_token
  }
  async request(token,tool,{params={},body}){
    const {path,httpMethod}=tool.schema
    check(tool.service==="calendar"&&/^(?:calendars\/|users\/me\/|freeBusy$)/.test(path),"invalid calendar operation")
    const extra={...params}
    const route=path.replace(/\{(\w+)\}/g,(_,name)=>{
      const v=extra[name];delete extra[name]
      check(v&&v!=="."&&v!=="..","invalid calendar parameter")
      return encodeURIComponent(v)
    })
    const url=new URL(route,base)
    for(const [k,v] of Object.entries(extra))for(const one of [].concat(v))url.searchParams.append(k,one)
    const r=await this.send(url,{method:httpMethod,headers:{authorization:"Bearer "+token,"content-type":"application/json"},body:body===undefined?undefined:JSON.stringify(body),redirect:"error",signal:AbortSignal.timeout(45000)})
    check(r.ok,"Google Calendar · HTTP "+r.status)
    if(r.status===204)return {completed:true}
    return safe(await r.json())
  }
}
