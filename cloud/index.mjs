import {createInterface} from "node:readline"
import {Calendar,span} from "./calendar.mjs"
import {Drive,accounts} from "./drive.mjs"
import {Providers,loadConfig,clean,check,problem} from "./providers.mjs"
import {Demo} from "./demo.mjs"
import {Cache} from "./cache.mjs"
import {options,words,route} from "./common.mjs"

const calendar=process.argv[2]==="x_cal"
const params=["--account","--calendar","--provider","-w","--tz","--from","--until","--where","--desc","--repeat","--guests","--remind"]
const flags=["--interactive","--json","--demo","--no-color","--offline","--apply","--dry-run","--permanent","--notify","--all-day"]
const rl=createInterface({input:process.stdin,crlfDelay:Infinity,terminal:false})
let app
// Keep view state and row IDs together. Returning never reissues an API call.
const trail=[]
let current
const snapshot=()=>structuredClone(Object.fromEntries(Object.entries(app)
  .filter(([k])=>!["api","cache","hints","color","json","cwd","width"].includes(k))))
function restore(state){
  for(const k of Object.keys(app))if(!(k in state)&&!["api","cache","hints","color","json","cwd","width"].includes(k))delete app[k]
  Object.assign(app,state)
  if(app.zone)process.env.TZ=app.zone
}
async function processRequest(req){
  const input=Array.isArray(req.args)?req.args:words(req.line||"")
  const {args,opt}=options(input,params,flags)
  if(!app){
    const api=new Providers(await loadConfig())
    const demo=!!opt["--demo"],offline=!!opt["--offline"]
    const source=demo?new Demo(api):api
    app=calendar?new Calendar(source,new Cache(demo),{demo,offline}):new Drive(source,new Cache(demo),{demo,offline})
  }else check(!["--demo","--offline","--interactive"].some(f=>opt[f]),"请在启动时选择运行模式")
  const interactive=typeof req.line==="string"&&req.line!==""||!!opt["--interactive"]
  const back=interactive&&args.length===2&&args[0]==="cd"&&args[1]===".."
  if(back && trail.length){
    const prev=trail.pop()
    restore(prev.state)
    current=prev.page
    return {...current,parent:trail.length>0||(!calendar&&!!app.account)}
  }
  if(back&&!calendar&&app.account&&!app.stack.length){args.splice(0,args.length,"home")}
  const prev=interactive&&current?{state:snapshot(),page:current}:null
  if(opt["--tz"]){
    try{new Intl.DateTimeFormat("en",{timeZone:opt["--tz"]})}catch{throw new Error("INVALID_INPUT")}
    app.zone=opt["--tz"];process.env.TZ=app.zone
    if(calendar){app.interval=span("agenda");app.rows=[];app.query=""}
  }
  if(calendar){
    if(opt["--account"]){check(["main","second"].includes(opt["--account"]),"--account main|second");app.account=opt["--account"];app.calendar="primary";app.label="";app.rows=[];app.calendars=[]}
    if(opt["--calendar"]){app.calendar=opt["--calendar"];app.label="selected";app.rows=[]}
  }else{
    const raw=opt["--provider"]||opt["--account"]||opt["-w"]
    if(raw)app.reset(accounts[+raw-1]||raw)
  }
  app.json=!!opt["--json"]
  app.color=!!req.color&&!opt["--no-color"]&&!app.json
  app.cwd=req.cwd||process.cwd()
  app.width=req.width||90
  const cmd=(args.shift()||(calendar&&!opt["--interactive"]?"agenda":"start")).toLowerCase()
  let result
  try{result=await app.run(cmd,args,opt)}
  catch(e){
    if(prev)restore(prev.state)
    if(!opt["--interactive"])throw e
    result={text:problem(e)+" · help"}
  }
  if(app.demo&&!app.json)result.text="  DEMO · 内存样例\n"+result.text
  const hints=cmd==="tools"?(await app.api.catalog(app.scope)).map(v=>v.name):[]
  const page={...result,prompt:clean(app.prompt),hints:app.hints,items:route(app),tools:hints}
  // Even writes initiated by an external editor invalidate prior row numbers.
  if(result.changed){trail.length=0;current=null}
  if(interactive){
    if(result.changed||cmd==="home" || cmd==="accounts" || opt["--apply"])trail.length=0
    else if(prev && !back && !["sync","refresh","pwd","login"].includes(cmd) && prev.page.text!==page.text){
      trail.push(prev)
      if(trail.length>24)trail.shift()
    }
    current=page
    page.parent=trail.length>0||(!calendar&&!!app.account)
  }
  return page
}
for await(const line of rl){
  let answer
  try{answer=await processRequest(JSON.parse(line))}
  catch(e){answer={error:problem(e),prompt:app&&clean(app.prompt),items:app?route(app):[],parent:!!current?.parent}}
  process.stdout.write(JSON.stringify(answer)+"\n")
}
