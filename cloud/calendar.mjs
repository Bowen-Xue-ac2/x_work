import {check,clean,UserError} from "./providers.mjs"
import {advanced,header,nth,color,output,select,payload} from "./common.mjs"
const DAY=86400000
const two=n=>String(n).padStart(2,"0")
export const ymd=d=>[d.getFullYear(),two(d.getMonth()+1),two(d.getDate())].join("-")
const hm=d=>two(d.getHours())+":"+two(d.getMinutes())
const floor=d=>new Date(d.getFullYear(),d.getMonth(),d.getDate())
const shift=(d,n)=>new Date(d.getFullYear(),d.getMonth(),d.getDate()+n)
const eventStart=e=>parseWhen(e.start)
const eventEnd=e=>parseWhen(e.end)
function parseWhen(stamp){
  if(stamp?.date)return date(stamp.date)
  const d=new Date(stamp?.dateTime)
  check(Number.isFinite(+d),"日程时间无效")
  return d
}
export function date(input,base=floor(new Date())){
  if(!input||input==="today")return floor(base)
  if(input==="tomorrow")return shift(base,1)
  if(input==="yesterday")return shift(base,-1)
  if(/^[+-]\d+d?$/.test(input)){
    const d=shift(base,parseInt(input,10))
    check(Number.isFinite(+d),"日期无效")
    return d
  }
  const value=/^\d{4}-\d{2}$/.test(input)?input+"-01":input
  check(/^\d{4}-\d{2}-\d{2}$/.test(value),"日期使用 YYYY-MM-DD、today 或 +1d")
  const d=new Date(value+"T00:00:00")
  check(ymd(d)===value,"日期无效")
  return d
}
function at(day,stamp){
  const clock=/^(\d{1,2}):(\d{2})$/.exec(stamp||"")
  if(!clock&&/^\d{4}-\d\d-\d\dT/.test(stamp)){
    const d=new Date(stamp);check(Number.isFinite(+d),"时间无效");return d
  }
  check(clock&&+clock[1]<24&&+clock[2]<60,"时间使用 HH:mm")
  const d=new Date(+day);d.setHours(+clock[1],+clock[2],0,0)
  check(d.getHours()===+clock[1]&&d.getMinutes()===+clock[2],"此时间在当前时区不存在")
  return d
}
export function span(view,when,end){
  let start=date(when),finish
  if(view==="month"){start=new Date(start.getFullYear(),start.getMonth(),1);finish=new Date(start.getFullYear(),start.getMonth()+1,1)}
  else if(view==="week"){start=shift(start,-((start.getDay()+6)%7));finish=shift(start,7)}
  else if(view==="day"||view==="today"){finish=shift(start,1)}
  else finish=end?date(end,start):shift(start,7)
  check(finish>start,"结束日期须晚于开始日期")
  return {start,finish,view}
}
export function clashes(events){
  const active=[],pairs=[]
  for(const row of [...events].filter(e=>e.status!=="cancelled"&&e.transparency!=="transparent"&&!e.attendees?.some(u=>u.self&&u.responseStatus==="declined")).sort((a,b)=>eventStart(a)-eventStart(b))){
    const start=eventStart(row),end=eventEnd(row)
    if(end<=start)continue
    for(let i=active.length-1;i>=0;i--){
      if(eventEnd(active[i])<=start){active.splice(i,1);continue}
      pairs.push([active[i],row])
    }
    active.push(row)
  }
  return pairs
}
function monthGrid(app,start,files){
  const day=ymd(new Date()),n=new Date(start.getFullYear(),start.getMonth()+1,0).getDate()
  const rows=["  Mo  Tu  We  Th  Fr  Sa  Su"]
  let line="  "+"    ".repeat((start.getDay()+6)%7)
  for(let i=0;i<n;i++){
    const d=shift(start,i)
    const busy=files.some(e=>eventStart(e)<shift(d,1)&&eventEnd(e)>d)
    line+=color(app,day===ymd(d)?"1;7;38;5;221":busy?"1;38;5;79":"38;5;246",two(i+1)+(busy?"•":" "))+" "
    if(d.getDay()===0||i===n-1){rows.push(line);line="  "}
  }
  return rows.join("\n")
}
const stamp=(s,e,zone)=>({start:{dateTime:s.toISOString(),timeZone:zone},end:{dateTime:e.toISOString(),timeZone:zone}})
const overlaps=(e,a,b)=>eventEnd(e)>a&&eventStart(e)<b
function buckets(value){
  if(Array.isArray(value?.ranges))return value.ranges
  return value?.from&&value?.until&&Array.isArray(value.items)?[value]:[]
}
// Replace a whole queried interval, including deletions. Keep disjoint recent
// intervals so opening a day does not invalidate a previously fetched month.
export function mergeCalendar(value,start,finish,items){
  const from=ymd(start),until=ymd(finish)
  const covered={from,until,items:[...items],updated:Date.now()}
  const known=new Set(items.map(e=>e.id))
  const rest=[]
  for(const prior of buckets(value)){
    const keep=prior.items.filter(e=>!known.has(e.id)&&!overlaps(e,start,finish))
    if(prior.until<from||prior.from>until){
      rest.push({...prior,items:keep})
      continue
    }
    if(prior.from<covered.from)covered.from=prior.from
    if(prior.until>covered.until)covered.until=prior.until
    covered.items.push(...keep)
  }
  covered.items.sort((a,b)=>eventStart(a)-eventStart(b))
  return {ranges:[covered,...rest.slice(0,11)]}
}
function draft(args,opt,zone,needTitle=true){
  const day=date(args[0])
  let timing,title
  if(args[1]==="all"||opt["--all-day"]){
    const finish=opt["--until"]?date(opt["--until"],day):shift(day,1)
    check(finish>day,"全天日程结束日不包含在内")
    timing={start:{date:ymd(day)},end:{date:ymd(finish)}}
    title=args.slice(args[1]==="all"?2:1).join(" ")
  }else{
    const first=at(day,args[1]),last=/^\+\d+m$/.test(args[2])?new Date(+first+parseInt(args[2])*60000):at(day,args[2])
    check(last>first,"结束时间须晚于开始时间，跨天请指定完整 ISO 时间")
    timing=stamp(first,last,zone)
    title=args.slice(3).join(" ")
  }
  if(needTitle)check(title,"请输入事件标题")
  if(title)timing.summary=title
  if(opt["--where"])timing.location=opt["--where"]
  if(opt["--desc"])timing.description=opt["--desc"]
  if(opt["--repeat"]){const r=opt["--repeat"].replace(/^RRULE:/,"");check(/^FREQ=[A-Z0-9_=;,+-]+$/i.test(r),"需要 RRULE");timing.recurrence=["RRULE:"+r.toUpperCase()]}
  if(opt["--remind"]){const minutes=Number(opt["--remind"]);check(Number.isInteger(minutes)&&minutes>=0&&minutes<=40320,"提醒时间无效");timing.reminders={useDefault:false,overrides:[{method:"popup",minutes}]}}
  if(opt["--guests"])timing.attendees=opt["--guests"].split(",").map(email=>({email:email.trim()}))
  return timing
}
function validLink(x){
  try{const u=new URL(x);return u.protocol==="https:"&&["calendar.google.com","www.google.com"].includes(u.hostname)?x:""}catch{return ""}
}
const hints="home calendars use account auth login agenda today day week month next prev goto search open read conflicts freebusy add move rename edit delete respond sync todo tools schema call help".split(" ")
const guide=[
  "x_cal  /  X_WORK β     --account main|second    --tz Asia/Shanghai",
  "  calendars · use N · account main|second · home · today",
  "  auth 查看授权 · login --apply 在浏览器补充当前账号的日历权限",
  "  agenda [FROM [UNTIL]]      结束日不包含在区间内",
  "  day YYYY-MM-DD · week · month YYYY-MM · prev · next",
  "  search WORD [--from DATE --until DATE] · open N",
  "  conflicts [FROM UNTIL] · freebusy [FROM UNTIL]",
  "  add today 14:00 +45m 讨论 --where 办公室 --remind 10",
  "  add tomorrow all 休假 · --repeat FREQ=WEEKLY · --guests EMAIL",
  "  move N tomorrow 13:00 14:00 · rename N TITLE",
  "  vim N   编辑日程描述 · :wq 保存 · drafts 查看本地副本",
  "  edit N @patch.json · respond N accepted · delete N --apply",
  "  todo N [新标题] · sync · --offline · --json · --dry-run",
  "  tools · schema NAME · call NAME @input.json [--apply]"
].join("\n")
export class Calendar{
  constructor(api,cache,opts={}){
    Object.assign(this,{api,cache,scope:"calendar",account:"main",calendar:"primary",rows:[],calendars:[],hints,zone:Intl.DateTimeFormat().resolvedOptions().timeZone||"UTC",...opts})
    this.interval=span("agenda")
  }
  get prompt(){return "x_cal / "+this.account+" / "+(this.label||"primary")}
  async pages(name,params){
    let token=""
    const all=[],seen=new Set()
    do{
      check(!seen.has(token)&&seen.size<500,"分页未完成")
      seen.add(token)
      const p=await this.api.call(this.account,name,{params:{...params,...token?{pageToken:token}:{}}})
      check(Array.isArray(p.items),"日历结果格式异常")
      all.push(...p.items)
      token=p.nextPageToken||""
    }while(token)
    return all
  }
  async directory(){
    const key=["calendars",this.account]
    let items
    if(this.offline){items=check((await this.cache.read(key))?.value,"此账号还没有离线日历")}
    else{
      items=await this.pages("calendar_calendarList_list",{maxResults:250,fields:"nextPageToken,items(id,summary,summaryOverride,primary,accessRole,timeZone,selected)"})
      await this.cache.save(key,items)
    }
    this.calendars=items;this.rows=[]
    return output(this,items,[header(this,"Calendars · "+this.account),...items.map((c,i)=>"  "+nth(i)+"  "+(c.primary?"★ ":"  ")+clean(c.summaryOverride||c.summary)+"   "+c.accessRole+"  "+c.timeZone),"  use N · use primary"].join("\n"))
  }
  async events(range,query="",cached=false){
    const {start,finish}=range
    const key=["events",this.account,this.calendar,this.zone]
    const search=query.toLocaleLowerCase()
    if(this.offline||cached){
      const data=await this.cache.read(key)
      if(!data&&cached&&!this.offline)return null
      check(data,"没有该账号和日历的离线数据，先执行 sync")
      const ranges=buckets(data.value).filter(v=>v.until>ymd(start)&&v.from<ymd(finish))
      const partial=!ranges.some(v=>v.from<=ymd(start)&&v.until>=ymd(finish))
      const items=ranges.flatMap(v=>v.items).filter(e=>overlaps(e,start,finish)&&(!search||[e.summary,e.description,e.location].join(" ").toLocaleLowerCase().includes(search)))
      items.sort((a,b)=>eventStart(a)-eventStart(b))
      const cover=ranges.map(v=>v.from+" – "+v.until).join(", ")
      return {items,partial,status:"本机 · 最近同步 "+new Date(data.updated).toLocaleString()+" · "+(cover||"区间未缓存")+(partial?" · 部分覆盖":"")}
    }
    const params={calendarId:this.calendar,timeMin:start.toISOString(),timeMax:finish.toISOString(),timeZone:this.zone,singleEvents:true,orderBy:"startTime",maxResults:500,showDeleted:false}
    if(query)params.q=query
    const items=(await this.pages("calendar_events_list",params)).filter(e=>e.status!=="cancelled"&&e.start&&e.end)
    let status=this.demo?"DEMO":"live"
    if(!query){
      const previous=await this.cache.read(key)
      const ok=await this.cache.save(key,mergeCalendar(previous?.value,start,finish,items))
      if(!ok)status+=" · 本机副本保存失败"
    }
    return {items,status}
  }
  async display(range,query="",cached=false){
    const result=await this.events(range,query,cached)
    if(!result)return output(this,{},"  x_cal β   ·   agenda   today   week   month   calendars   help")
    const {items,status}=result
    this.interval=range
    this.query=query
    this.rows=items.map(event=>({event,title:event.summary||"(无标题)",origin:{App:"calendar",Space:this.account,Peer:this.calendar,Item:event.id,URL:validLink(event.htmlLink)}}))
    const title=ymd(range.start)+" → "+ymd(range.finish)+"  ·  "+items.length+"  ·  "+this.zone
    const lines=[header(this,title),color(this,"38;5;246","  "+status)]
    if(range.view==="month")lines.push(monthGrid(this,range.start,items))
    const conflict=clashes(items)
    if(range.view==="conflicts"){
      for(const [a,b] of conflict)lines.push("  "+color(this,"38;5;203","! ")+nth(items.indexOf(a))+" "+clean(a.summary)+" × "+nth(items.indexOf(b))+" "+clean(b.summary)+" · "+ymd(eventStart(b))+" "+hm(eventStart(b)))
      if(!conflict.length)lines.push(result.partial?"  缓存中未发现冲突，无法判断完整区间":"  区间内没有冲突")
      return output(this,conflict,lines.join("\n"))
    }
    const busy=new Set(conflict.flat())
    let prev=""
    for(const [i,{event:e,title}] of this.rows.entries()){
      const a=eventStart(e),b=eventEnd(e)
      if(ymd(a)!==prev){prev=ymd(a);lines.push(color(this,"1;38;5;147","  "+prev+"  "+"日一二三四五六"[a.getDay()]))}
      const clock=e.start.date?("全天"+(ymd(shift(a,1))!==ymd(b)?" → "+ymd(shift(b,-1)):"")):(hm(a)+"–"+(ymd(b)!==ymd(a)?ymd(b)+" ":"")+hm(b))
      lines.push("  "+color(this,"38;5;245",nth(i))+"  "+color(this,busy.has(e)?"1;38;5;203":"38;5;79",clock+(busy.has(e)?" !":""))+"  "+clean(title)+(e.location?"  · "+clean(e.location):""))
    }
    if(!items.length)lines.push(result.partial?"  缓存中无匹配日程 · 在线执行 sync 获取完整区间":"  无日程")
    return output(this,items,lines.join("\n"))
  }
  async run(cmd,args,opt){
    if(cmd==="help"||cmd==="--help"||cmd==="-h")return {text:guide}
    if(["tools","schema","call"].includes(cmd))return advanced(this,cmd,args,opt)
    if(cmd==="auth"||cmd==="login"){
      check(!this.offline,"离线时不检查账号")
      if(cmd==="login"&&(opt["--dry-run"]||!opt["--apply"]))return output(this,{account:this.account,command:"x_cal --account "+this.account+" login --apply",scope:"calendar"})
      if(this.demo)return output(this,{account:this.account,calendar:"demo"})
      const auth=await this.api.calendarAuth()
      const result=await (cmd==="auth"?auth.status(this.account):auth.login(this.account))
      return output(this,result)
    }
    if(cmd==="account"){
      if(!args.length)return output(this,{account:this.account,zone:this.zone},this.account+" · "+this.zone)
      check(["main","second"].includes(args[0]),"account main|second")
      this.account=args[0];this.calendar="primary";this.label="";this.rows=[];this.calendars=[]
      return this.directory()
    }
    if(cmd==="calendars"||cmd==="ls")return this.directory()
    if(cmd==="use"||cmd==="cd"){
      if(args[0]==="primary"||args[0]===".."){this.calendar="primary";this.label=""}
      else{const c=select(this.calendars,args[0],"日历");this.calendar=c.id;this.label=clean(c.summaryOverride||c.summary)}
      this.rows=[]
      return this.display(span("agenda"))
    }
    if(cmd==="next"||cmd==="prev"){
      const p=this.interval,n=cmd==="next"?1:-1
      if(p.view==="month")return this.display(span("month",ymd(new Date(p.start.getFullYear(),p.start.getMonth()+n,1))))
      const days=Math.max(1,Math.round((p.finish-p.start)/DAY))
      return this.display({view:p.view,start:shift(p.start,days*n),finish:shift(p.finish,days*n)},this.query)
    }
    if(cmd==="sync"||cmd==="refresh")return this.display(this.interval,this.query)
    if(cmd==="search"||cmd==="find"){
      const q=check(args.join(" "),"search 关键词")
      return this.display(span("search",opt["--from"]||"-90d",opt["--until"]||ymd(shift(floor(new Date()),91))),q)
    }
    if(cmd==="start")return this.display(span("agenda"),"",true)
    if(["today","day","week","month","agenda","conflicts","home","goto","freebusy"].includes(cmd)){
      const range=span(cmd==="home"?"agenda":cmd==="goto"?"day":cmd,opt["--from"]||args[0],opt["--until"]||args[1])
      if(cmd!=="freebusy")return this.display(range)
      check(!this.offline,"离线时可用 conflicts")
      const data=await this.api.call(this.account,"calendar_freebusy_query",{body:{timeMin:range.start.toISOString(),timeMax:range.finish.toISOString(),timeZone:this.zone,items:[{id:this.calendar}]}})
      const c=Object.values(data.calendars||{})[0]
      check(c&&!c.errors?.length,"无法读取忙闲")
      this.rows=[]
      return output(this,data,[header(this,"Free / busy · "+c.busy.length),...c.busy.map(x=>"  "+new Date(x.start).toLocaleString()+" – "+new Date(x.end).toLocaleString())].join("\n"))
    }
    if(cmd==="read"||cmd==="open"||cmd==="cat"){
      const r=select(this.rows,args[0],"日程")
      const e=this.offline?r.event:await this.api.call(this.account,"calendar_events_get",{params:{calendarId:this.calendar,eventId:r.event.id}})
      return output(this,e,[header(this,clean(e.summary)), "  "+eventStart(e).toLocaleString()+" → "+eventEnd(e).toLocaleString(),clean(e.location),clean(e.description),clean(e.hangoutLink||e.htmlLink)].filter(Boolean).join("\n"))
    }
    if(!["add","new","move","mv","rename","edit","respond","delete","rm"].includes(cmd))throw new UserError("未知日历命令 · help")
    check(!this.offline,"离线期间不写入")
    const create=cmd==="add"||cmd==="new",del=cmd==="delete"||cmd==="rm"
    const r=create?null:select(this.rows,args[0],"日程")
    let body
    if(create)body=draft(args,opt,this.zone)
    else if(cmd==="move"||cmd==="mv")body=draft(args.slice(1),opt,this.zone,false)
    else if(cmd==="rename")body={summary:check(args.slice(1).join(" "),"rename N 标题")}
    else if(cmd==="edit")body=await payload(args.slice(1).join(" "),this.cwd)
    else if(cmd==="respond"){
      const status=args[1]
      check(["accepted","declined","tentative","needsAction"].includes(status),"respond N accepted|declined|tentative")
      const me=check(r.event.attendees?.find(a=>a.self),"当前账号不在参与人列表")
      body={attendeesOmitted:true,attendees:[{email:me.email,responseStatus:status}]}
    }
    const name="calendar_events_"+(del?"delete":create?"insert":"patch")
    const input={params:{calendarId:this.calendar,...r?{eventId:r.event.id}:{},sendUpdates:opt["--notify"]?"all":"none"},...body?{body}:{}}
    if(opt["--dry-run"])return output(this,{name,input})
    if(del||opt["--notify"]||cmd==="respond"||body?.attendees)check(opt["--apply"],"确认目标后附加 --apply")
    const result=await this.api.call(this.account,name,input)
    this.rows=[]
    check(del?result?.completed===true:result?.id&&(create||result.id===r.event.id),"日历回执不匹配，请先刷新核对，勿重复提交")
    let status="已确认 · "+clean(result.summary||r?.title||"")+" · sync 刷新"
    try{await this.events(this.interval)}catch{status+=" · 离线数据待刷新"}
    return {...output(this,result,status),changed:true}
  }
}
