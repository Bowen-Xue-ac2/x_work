import {ymd} from "./calendar.mjs"
import {UserError} from "./providers.mjs"

export class Demo{
  constructor(schema){
    this.schemaSource=schema
    this.seq=0;this.sent=[]
    const today=ymd(new Date())
    this.seed=["Team standup","项目讨论","Write release notes"].map((summary,i)=>({
      id:"event"+i,summary,start:{dateTime:today+"T"+["09:00","09:15","11:00"][i]+":00"},
      end:{dateTime:today+"T"+["09:30","10:00","12:00"][i]+":00"},attendees:[{email:"demo@example.invalid",self:true}]
    }))
    this.drive=new Map();this.agendas=new Map()
  }
  catalog(scope){return this.schemaSource.catalog(scope)}
  schema(scope,name){return this.schemaSource.schema(scope,name)}
  anchor(){return "workspace"}
  async call(account,name,input={}){
    this.sent.push({name,account,input})
    const {body={},params={}}=input
    if(name==="calendar_calendarList_list")return {items:[{id:"primary",primary:true,summary:"Example",accessRole:"owner",timeZone:"Asia/Shanghai"}]}
    if(!this.agendas.has(account))this.agendas.set(account,structuredClone(this.seed))
    const events=this.agendas.get(account)
    const time=v=>new Date(v.dateTime||v.date+"T00:00:00")
    const within=r=>events.filter(e=>(!r.timeMin||time(e.end)>new Date(r.timeMin))&&(!r.timeMax||time(e.start)<new Date(r.timeMax))).sort((a,b)=>time(a.start)-time(b.start))
    if(name==="calendar_events_list")return {items:structuredClone(within(params).filter(e=>!params.q||[e.summary,e.description,e.location].join(" ").toLowerCase().includes(params.q.toLowerCase())))}
    if(name==="calendar_freebusy_query")return {calendars:{primary:{busy:within(body).map(e=>({start:time(e.start).toISOString(),end:time(e.end).toISOString()}))}}}
    if(name==="calendar_events_insert"){
      const event={id:"event-new-"+ ++this.seq,...body}
      events.push(event);return event
    }
    if(name.startsWith("calendar_events_")){
      const event=events.find(e=>e.id===params.eventId)
      if(!event)throw new UserError("unknown demo event")
      if(name.endsWith("delete")){this.agendas.set(account,events.filter(e=>e!==event));return {completed:true}}
      return Object.assign(event,body)
    }
    if(!this.drive.has(account))this.drive.set(account,[{id:"notes",name:"Notes",folder:true,parent:"root"},{id:"readme",name:"README.md",size:200,parent:"root"},{id:"memo",name:"Meeting.txt",size:60,parent:"notes"}])
    const items=this.drive.get(account)
    const entry=f=>account==="quark"?{fid:f.id,filename:f.name,file_type:f.folder?0:1,parent_fid:f.parent,size:f.size}:account==="onedrive"?{id:f.id,name:f.name,folder:f.folder?{}:undefined,size:f.size,parentReference:{id:f.parent}}:{id:f.id,name:f.name,mimeType:f.folder?"application/vnd.google-apps.folder":"text/plain",size:f.size,parents:[f.parent]}
    const list=parent=>items.filter(v=>!v.trashed&&(v.parent===parent||["workspace","0"].includes(parent)&&v.parent==="root")).map(entry)
    if(name==="drive_files_list"){
      if(params.q?.startsWith("trashed=true"))return {files:items.filter(i=>i.trashed).map(entry)}
      const term=params.q?.match(/name contains '(.+)'/)?.[1]
      return {files:term?items.filter(i=>!i.trashed&&i.name.includes(term)).map(entry):list(params.q?.match(/'(.+)' in parents/)?.[1]||"root")}
    }
    if(name.startsWith("graph_drive_")&&name.endsWith("_list"))return {value:list(params.itemId||"root")}
    if(name==="graph_drive_search")return {value:items.filter(i=>i.name.includes(params.search)).map(entry)}
    if(name==="quark_browse")return {data:{file_list:list(input.parentFid)}}
    if(name==="quark_search")return {data:{file_list:items.filter(i=>i.name.includes(input.keyword)).map(entry)}}
    const row=items.find(i=>i.id===(params.fileId||params.itemId||input.items?.[0]?.fid||input.fids?.[0]))
    if(name==="drive_files_get"||name==="graph_drive_item_get")return entry(row)
    if(["quark_create_folder","graph_drive_folder_create","drive_files_create"].includes(name)){
      const p=params.parentId||body.parents?.[0]||input.parentFid
      const value={id:"D"+ ++this.seq,name:body.name||input.dirPath,folder:body.mimeType!=="text/plain",parent:p==="0"?"root":p}
      items.push(value)
      return entry(value)
    }
    if(row&&["drive_files_delete","graph_drive_item_delete"].includes(name)){
      items.splice(items.indexOf(row),1)
      return {completed:true}
    }
    if(row&&["drive_files_copy","graph_drive_item_copy"].includes(name)){
      const copy={...row,id:"copy"+ ++this.seq,parent:body.parentReference?.id||body.parents?.[0],name:body.name||row.name}
      items.push(copy)
      return entry(copy)
    }
    if(row&&["drive_files_update","graph_drive_item_update","quark_rename","quark_move"].includes(name)){
      row.name=body.name||input.items?.[0]?.new_name||row.name
      if("trashed" in body)row.trashed=body.trashed
      if("starred" in body)row.starred=body.starred
      row.parent=body.parentReference?.id||params.addParents||input.targetFid||row.parent
      return entry(row)
    }
    return {demo:true,tool:name,account}
  }
}
