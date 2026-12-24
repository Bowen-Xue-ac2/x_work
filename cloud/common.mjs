import {readFile} from "node:fs/promises"
import {resolve} from "node:path"
import {check,clean,safe,UserError} from "./providers.mjs"

export const pretty=x=>JSON.stringify(safe(x),null,2)
export function words(text){
  let tokens=[],part="",quote="",started=false
  for(let i=0;i<text.length;i++){
    const c=text[i]
    if(quote){
      if(c===quote)quote=""
      else if(c==="\\"&&text[i+1]===quote){part+=quote;i++}
      else part+=c
    }else if(c==="'"||c==='"'){quote=c;started=true}
    else if(/\s/.test(c)){if(started){tokens.push(part);part="";started=false}}
    else{part+=c;started=true}
  }
  check(!quote,"引号未闭合")
  if(started)tokens.push(part)
  return tokens
}
export function options(tokens,params,flags){
  const args=[],opt={}
  for(let i=0;i<tokens.length;i++){
    const t=tokens[i]
    if(t==="--"){args.push(...tokens.slice(i+1));break}
    if(params.includes(t)){
      check(i+1<tokens.length,t+" 缺少参数")
      opt[t]=tokens[++i]
    }else if(flags.includes(t)){opt[t]=true}
    else args.push(t)
  }
  return {args,opt}
}
export function select(items,ref,what="条目"){
  check(/^\d+$/.test(ref)&&+ref>=1&&+ref<=items.length,"请选择当前"+what+"编号")
  return items[Number(ref)-1]
}
export const nth=n=>String(n+1).padStart(2,"0")
export const color=(app,code,s)=>app.color?"\x1b["+code+"m"+s+"\x1b[0m":String(s)
export const header=(app,title)=>"  "+color(app,"1;38;5;81","◆  "+title)
export async function payload(spec,cwd){
  check(spec,"使用 @request.json 或内联 JSON")
  const raw=spec.startsWith("@")?await readFile(resolve(cwd,spec.slice(1)),"utf8"):spec
  check(raw.length<2<<20,"输入文件过大")
  let v
  try{v=JSON.parse(raw.replace(/^\uFEFF/,""))}catch{throw new UserError("无效 JSON · call TOOL @request.json")}
  check(v&&typeof v==="object"&&!Array.isArray(v),"使用 JSON 对象")
  return v
}
export function output(app,value,text){
  return {text:app.json?pretty(value):text??pretty(value)}
}
export async function advanced(app,cmd,args,opt){
  const list=await app.api.catalog(app.scope)
  if(cmd==="tools"){
    const v=list.filter(t=>!args[0]||t.name.toLowerCase().includes(args[0].toLowerCase()))
    return output(app,v,[header(app,"API · "+v.length),...v.map(t=>"  "+color(app,t.write?"38;5;221":"38;5;79",t.write?"WRITE":"READ ")+"  "+t.name),"  schema NAME   ·   call NAME @file.json"].join("\n"))
  }
  const tool=check(list.find(t=>t.name===args[0]),"先用 tools 查询接口名")
  if(cmd==="schema")return output(app,await app.api.schema(app.scope,tool.name))
  check(!app.offline,"离线模式不调用远端")
  const body=args.length<2?{}:await payload(args.slice(1).join(" "),app.cwd)
  const account=app.account
  check((["main","second"].includes(account)?["calendar","google"].includes(tool.provider):tool.provider===account),"请选择对应账号")
  if(opt["--dry-run"])return output(app,{account,tool:tool.name,write:tool.write,input:safe(body)})
  if(tool.write)check(opt["--apply"],"写入命令请使用 call "+tool.name+" @file.json --apply")
  check(!app.demo,"示例环境只预览高级命令，请使用 --dry-run")
  const result=await app.api.call(account,tool.name,body)
  if(tool.write){app.rows=[];if(app.pages)app.pages=[]}
  return output(app,result)
}
export function route(app){
  return app.rows.map(r=>({Title:clean(r.title),Origin:r.origin||{}}))
}
