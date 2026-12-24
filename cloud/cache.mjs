import {readFile,writeFile,mkdir,rename,readdir} from "node:fs/promises"
import {spawn} from "node:child_process"
import {join} from "node:path"
import {createHash,randomUUID} from "node:crypto"
import {UserError} from "./providers.mjs"

const fingerprint=value=>createHash("sha256").update(JSON.stringify(value)).digest("hex")
const dir=()=>join(process.env.LOCALAPPDATA,"X_work","cloud","cache")
function transform(input,seal){
  if(process.platform!=="win32")throw new UserError("system cache unavailable")
  const method=seal?"Protect":"Unprotect"
  const script="$ErrorActionPreference='Stop';Add-Type -AssemblyName System.Security;$raw=[Convert]::FromBase64String([Console]::In.ReadToEnd());$v=[Security.Cryptography.ProtectedData]::"+method+"($raw,$null,[Security.Cryptography.DataProtectionScope]::CurrentUser);[Console]::Write([Convert]::ToBase64String($v))"
  return new Promise((resolve,reject)=>{
    const p=spawn(join(process.env.SystemRoot,"System32","WindowsPowerShell","v1.0","powershell.exe"),["-NoLogo","-NoProfile","-NonInteractive","-Command",script],{windowsHide:true,stdio:["pipe","pipe","ignore"]})
    const chunks=[]
    const timer=setTimeout(()=>p.kill(),25000)
    p.on("error",reject)
    p.stdout.on("data",s=>chunks.push(s))
    p.stdin.on("error",()=>{})
    p.on("close",code=>{
      clearTimeout(timer)
      if(code!==0||chunks.length===0)reject(new UserError("本机缓存不可用"))
      else resolve(Buffer.from(Buffer.concat(chunks).toString("ascii"),"base64"))
    })
    p.stdin.end(input.toString("base64"))
  })
}
export class Cache{
  constructor(demo=false){this.demo=demo;this.memory=new Map()}
  async read(key){
    const k=fingerprint(key)
    if(this.memory.has(k))return this.memory.get(k)
    if(this.demo)return null
    try{
      const raw=await readFile(join(dir(),k+".bin"))
      const data=JSON.parse((await transform(raw,false)).toString("utf8"))
      if(data.key!==k)return null
      this.memory.set(k,data)
      return data
    }catch{return null}
  }
  async save(key,value){
    const k=fingerprint(key),data={key:k,updated:Date.now(),value}
    this.memory.set(k,data)
    if(this.demo)return true
    try{
      const buf=Buffer.from(JSON.stringify(data))
      if(buf.length>24<<20)return false
      const sealed=await transform(buf,true)
      await mkdir(dir(),{recursive:true})
      const temp=join(dir(),randomUUID()+".new")
      await writeFile(temp,sealed,{flag:"wx",mode:0o600})
      await rename(temp,join(dir(),k+".bin"))
      return true
    }catch{return false}
  }
}
