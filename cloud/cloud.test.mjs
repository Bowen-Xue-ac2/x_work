// Run with node --test cloud/cloud.test.mjs. No account or external API needed.
import test from "node:test"
import assert from "node:assert/strict"
import {createHash} from "node:crypto"
import {fileURLToPath} from "node:url"
import {spawnSync} from "node:child_process"
import {Calendar,clashes,date,span,ymd} from "./calendar.mjs"
import {Drive,accounts,asEntry} from "./drive.mjs"
import {Cache} from "./cache.mjs"
import {Demo} from "./demo.mjs"
import {CalendarAuth} from "./oauth.mjs"
import {Providers,safe,clean,problem} from "./providers.mjs"
import {words,options,advanced,route} from "./common.mjs"

const sample=()=>new Calendar(new Demo(),new Cache(true),{demo:true,json:true})
const drive=account=>new Drive(new Demo(),new Cache(true),{account,demo:true,json:true,cwd:process.cwd()})
const run=async (app,line,opt={})=>{const [cmd,...args]=words(line);return JSON.parse((await app.run(cmd,args,opt)).text)}
const dry={"--dry-run":true},apply={"--apply":true}
const event=(id,start,end,extra={})=>({id,summary:id,start:{dateTime:start},end:{dateTime:end},...extra})
test("calendar leap day, Monday weeks and exclusive end",()=>{
  assert.equal(ymd(date("2024-02-29")),"2024-02-29")
  assert.throws(()=>date("2025-02-29"))
  assert.throws(()=>span("agenda","today","today"))
  assert.equal(ymd(span("week","2025-01-01").start),"2024-12-30")
  assert.equal(ymd(span("month","2024-02").finish),"2024-03-01")
  assert.equal(ymd(span("agenda","2024-02-28","+2d").finish),"2024-03-01")
})
test("timezone honors DST gaps, offsets and midnight rollover",async()=>{
  const original=process.env.TZ
  try{
    process.env.TZ="America/New_York"
    const app=sample()
    const day=span("day","2026-03-08")
    assert.equal(+day.finish- +day.start,23*3600000)
    await assert.rejects(run(app,"add 2026-03-08 02:30 +15m gap",dry))
    const v=await run(app,"add 2026-03-08 23:30 +60m case",dry)
    assert.equal(v.input.body.end.dateTime,"2026-03-09T04:30:00.000Z")
  }finally{if(original===undefined)delete process.env.TZ;else process.env.TZ=original}
})
test("clashes exclude touching, declined, cancelled and transparent meetings",()=>{
  const meeting=(id,lo,hi,extra)=>event(id,"2026-01-02T"+lo+":00Z","2026-01-02T"+hi+":00Z",extra)
  const v=[meeting("a","09:00","10:00"),meeting("b","10:00","10:30"),meeting("c","09:01","09:02"),meeting("d","09:00","12:00",{attendees:[{self:true,responseStatus:"declined"}]}),meeting("e","09:00","12:00",{status:"cancelled"}),meeting("f","09:00","12:00",{transparency:"transparent"})]
  assert.deepEqual(clashes(v).map(v=>v.map(e=>e.id)),[["a","c"]])
  assert.equal(clashes([...v,{id:"day",start:{date:"2026-01-02"},end:{date:"2026-01-03"}}]).length,4)
})
test("calendar pages use the latest token and abort cycles",async()=>{
  const app=sample(),tokens=[]
  app.api.call=async(a,t,{params})=>{tokens.push(params.pageToken);return {items:[tokens.length],nextPageToken:tokens.length===1?"next":""}}
  assert.deepEqual(await app.pages("list",{}),[1,2]);assert.deepEqual(tokens,[undefined,"next"])
  app.api.call=async()=>({items:[],nextPageToken:"same"})
  await assert.rejects(app.pages("list",{}),/分页/)
})
test("calendar creates, previews and edits in-memory events with one dispatch each",async()=>{
  const app=sample()
  const v=await run(app,"add tomorrow all 休假",{...dry,"--repeat":"FREQ=WEEKLY","--remind":"0"})
  assert.equal(v.input.body.start.date,ymd(date("tomorrow")))
  assert.equal(v.input.body.end.date,ymd(date("+2d")))
  assert.deepEqual(v.input.body.recurrence,["RRULE:FREQ=WEEKLY"])
  assert.equal(v.input.body.reminders.overrides[0].minutes,0)
  await assert.rejects(run(app,"add tomorrow all Test",{"--guests":"example@example.invalid"}))
  assert.equal(app.api.sent.length,0)
  assert.equal((await run(app,"day tomorrow")).length,0)
  await run(app,"add tomorrow 11:00 +45m 讨论")
  assert.equal((await run(app,"day tomorrow"))[0].summary,"讨论")
  assert.equal(route(app)[0].Origin.App,"calendar")
  await run(app,"rename 1 Test")
  await run(app,"day tomorrow")
  await run(app,"move 1 tomorrow 11:00 +30m")
  await run(app,"day tomorrow")
  await assert.rejects(run(app,"delete 1"))
  await run(app,"delete 1",apply)
  assert.equal((await run(app,"day tomorrow")).length,0)
  assert.equal(app.api.sent.filter(v=>v.name.endsWith("_insert")).length,1)
  assert.equal(app.api.sent.filter(v=>v.name.endsWith("_patch")).length,2)
  assert.equal(app.api.sent.filter(v=>v.name.endsWith("_delete")).length,1)
  assert.equal((await run(app,"conflicts today +1d")).length,1)
  assert.equal((await run(app,"search standup")).length,1)
  assert.equal((await run(app,"sync")).length,1)
  await run(app,"today")
  await assert.rejects(run(app,"respond 1 accepted"))
  assert.equal((await run(app,"respond 1 accepted",apply)).attendees[0].responseStatus,"accepted")
})
test("offline cache keeps adjacent and disjoint ranges, respects deletions, never dispatches",async()=>{
  const app=sample()
  await run(app,"agenda today +7d")
  await run(app,"day tomorrow")
  await run(app,"day +60d")
  app.offline=true
  const count=app.api.sent.length
  assert.equal((await run(app,"today")).length,3)
  assert.equal((await app.events(span("agenda"))).partial,false)
  assert.equal((await app.events(span("day","+12d"))).partial,true)
  await assert.rejects(run(app,"add today all fail"))
  await assert.rejects(run(app,"freebusy"))
  assert.equal(count,app.api.sent.length)
  app.offline=false
  await run(app,"today")
  await run(app,"delete 2",apply)
  app.offline=true
  assert.equal((await run(app,"agenda")).length,2)
  await assert.rejects(run(app,"account second"))
  assert.equal(app.rows.length,0)
})
test("directory browsing, path, selection and dry runs on all providers",async()=>{
  const app=new Drive(new Demo(),new Cache(true),{demo:true,json:true})
  await assert.rejects(run(app,"ls"))
  for(const [i,account] of accounts.entries()){
    const root=await run(app,String(i+1))
    assert.equal(root.files.length,2)
    assert.equal(route(app)[0].Origin.Space,account)
    assert.equal((await run(app,"open 1")).files.length,1)
    assert.equal((await run(app,"pwd")).path,"/Notes")
    await run(app,"up")
    const count=app.api.sent.length
    assert.equal((await run(app,"rename 2 新文件",dry)).account,account)
    assert.equal((await run(app,"mv 2 1",dry)).account,account)
    await assert.rejects(run(app,"share 2 example@example.invalid"))
    assert.equal(count,app.api.sent.length)
    await run(app,"mkdir library")
    assert.equal((await run(app,"ls")).files.length,3)
    await run(app,"rename 2 test.md")
    assert.equal((await run(app,"search test")).files.length,1)
    app.offline=true
    await run(app,"ls")
    await assert.rejects(run(app,"mkdir blocked"))
    await assert.rejects(run(app,"upload anything"))
    app.offline=false
    await run(app,"home")
    assert.equal(app.rows.length,0)
  }
})
test("drive destructive actions and preview target exactly one selected id",async()=>{
  const d=drive("main")
  await run(d,"ls")
  await assert.rejects(run(d,"rm 2"))
  const p=await run(d,"rm 2",dry)
  assert.equal(p.tool,"drive_files_update")
  assert.equal(p.input.params.fileId,"readme")
  assert.equal(p.input.body.trashed,true)
  assert.equal((await run(d,"rm 2",{...dry,"--permanent":true})).tool,"drive_files_delete")
  await run(d,"rm 2",apply)
  assert.equal(d.rows.length,0)
  assert.equal((await run(d,"trash")).files.length,1)
  await run(d,"restore 1")
  assert.equal((await run(d,"ls")).files.length,2)
  assert.equal((await run(d,'share 2 u@example.invalid',dry)).input.body.role,"reader")
  const q=drive("quark");await run(q,"ls")
  await assert.rejects(run(q,"rm 1",apply),/夸克/)
  assert.throws(()=>asEntry("main",{name:"missing id"}))
})
test("pagination refuses foreign hosts and recurring page tokens",async()=>{
  const d=drive("onedrive")
  d.api.call=async()=>({value:[],"@odata.nextLink":"https://example.invalid/?$skiptoken=bad"})
  await assert.rejects(run(d,"ls"))
  d.api.call=async(a,n,v)=>v.query.$skiptoken==="ok"?{value:[{id:"n2",name:"B"}]}:{value:[{id:"n1",name:"A"}],"@odata.nextLink":"https://graph.microsoft.com/v1.0/me/drive/root/children?%24skiptoken=ok"}
  await run(d,"ls")
  assert.equal((await run(d,"all")).files.length,2)
  assert.equal((await run(d,"prev")).files[0].id,"n1")
  d.reset("main")
  d.api.call=async()=>({files:[],nextPageToken:"loop"})
  await run(d,"ls")
  await assert.rejects(run(d,"all"),/重复/)
})
test("Google transfer resumes only its stored account and checkpoint",async()=>{
  const app=drive("main")
  await run(app,"ls")
  const requests=[]
  app.api.call=async(account,tool,input)=>{requests.push(input);return {transferId:"demo-id",state:"paused",checkpoint:3}}
  await run(app,'download 2 "out file.txt"')
  await run(app,"resume demo-id")
  assert.equal(requests[1].checkpoint,3)
  assert.equal(requests[1].output,requests[0].output)
  app.reset("second")
  await assert.rejects(run(app,"resume demo-id"))
  assert.equal(requests.length,2)
})
test("advanced mode enforces service, offline, demo, preview and apply boundaries",async()=>{
  const a=drive("main")
  const tool="drive_files_create"
  let count=0
  a.api={catalog:async()=>[{name:tool,provider:"google",write:true}],call:async()=>({count:++count})}
  const call=opt=>advanced(a,"call",[tool,"{}"],opt)
  await assert.rejects(call(apply))
  await call({...dry,...apply})
  a.demo=false
  await assert.rejects(call({}))
  a.offline=true
  await assert.rejects(call(apply))
  a.offline=false
  a.reset("quark")
  await assert.rejects(call(apply))
  a.reset("main")
  await call(apply)
  assert.equal(count,1)
})
test("command quoting and credential sanitization",()=>{
  assert.deepEqual(words('upload "D:\\My Documents\\中文.txt" label'),["upload","D:\\My Documents\\中文.txt","label"])
  assert.deepEqual(options(["a","--","--apply"],[],["--apply"]),{args:["a","--apply"],opt:{}})
  assert.throws(()=>words('open "unterminated'))
  assert.deepEqual(safe({id:"item",nested:[{access_token:"fake",uploadUrl:"test","@microsoft.graph.downloadUrl":"sensitive"}]}),{id:"item",nested:[{}]})
  assert.equal(clean("\x1b[2Jhello\u202e"),"[2Jhello")
  assert.ok(!problem(new Error("private data")).includes("private"))
})
test("typed catalog can mark downloads as local writes without reading secrets",async()=>{
  const api=new Providers({})
  api.modulesFor=async n=>({tools:n==="google"?[{name:"drive_files_download"}]:n==="onedrive"?[{name:"graph_drive_download"}]:[]})
  assert.deepEqual((await api.catalog("drive")).map(v=>v.write),[true,true])
})
test("calendar consent rejects wrong account and invalid loopback state",async()=>{
  const cache=new Cache(true),email="review@example.invalid",client={client_id:"example",client_secret:"test"}
  let profile="wrong@example.invalid",states=0,challenge
  const send=async(url,o)=>{
    if(String(url).includes("/userinfo"))return Response.json({email:profile,email_verified:true})
    if(String(url).endsWith("/token")){
      if(o.body.has("code_verifier"))assert.equal(createHash("sha256").update(o.body.get("code_verifier")).digest("base64url"),challenge)
      return Response.json({access_token:"demo",refresh_token:"example",expires_in:1200})
    }
    assert.ok(String(url).endsWith("calendars/a%40b/events?q=term"))
    assert.equal(o.headers.authorization,"Bearer demo")
    return Response.json({items:[]})
  }
  const launch=(url,fail)=>{
    const u=new URL(url),returnTo=u.searchParams.get("redirect_uri")
    challenge=u.searchParams.get("code_challenge")
    void (async()=>{
      assert.equal((await fetch(returnTo+"?state=wrong&code=bad")).status,400)
      const ok=await fetch(returnTo+"?state="+u.searchParams.get("state")+"&code=demo")
      assert.equal(ok.status,200);states++
    })().catch(fail)
  }
  const auth=new CalendarAuth({},{cache,send,launch})
  auth.current=async a=>({client,id:createHash("sha256").update(email+"\0"+client.client_id).digest("base64url"),scopes:[]})
  await assert.rejects(auth.login("second"),/不匹配/)
  assert.equal(cache.memory.size,0)
  profile=email
  await auth.login("second")
  assert.equal((await auth.status("second")).calendar,"x_cal")
  assert.equal((await auth.status("main")).calendar,"missing")
  auth.tokens.clear()
  const token=await auth.authorization("second")
  const tool={service:"calendar",schema:{path:"calendars/{calendarId}/events",httpMethod:"GET"}}
  assert.deepEqual(await auth.request(token,tool,{params:{calendarId:"a@b",q:"term"}}),{items:[]})
  await new Promise(r=>setTimeout(r,25));assert.equal(states,2)
})
test("persistent helper clears previous workspace on errors and handles JSON",()=>{
  const entry=fileURLToPath(new URL("./index.mjs",import.meta.url))
  const input=[{args:["--demo","-w","1","ls","--json"]},{line:"-w 3 cd 99"},{line:"ls --json"}].map(x=>JSON.stringify(x)).join("\n")+"\n"
  const r=spawnSync(process.execPath,[entry,"x_drive"],{input,encoding:"utf8",windowsHide:true,timeout:7000})
  assert.equal(r.status,0)
  const [a,b,c]=r.stdout.trim().split(/\r?\n/).map(v=>JSON.parse(v))
  assert.equal(JSON.parse(a.text).files.length,2);assert.equal(b.items.length,0);assert.ok(b.error)
  assert.equal(c.items[0].Origin.Space,"onedrive")
})
