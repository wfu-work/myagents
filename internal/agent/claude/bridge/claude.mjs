// Stdio is a private child-process pipe. Protocol data only on stdout.
import {query, listSessions, getSessionMessages} from "@anthropic-ai/claude-agent-sdk"
import {randomUUID} from "node:crypto"
import {createInterface} from "node:readline"
import {realpathSync} from "node:fs"

const cwd=realpathSync(process.cwd()), binary=process.argv[2]
const send=value=>process.stdout.write(JSON.stringify(value)+"\n")
const clean = s=>String(s||"").replace(/(bearer\s+|sk-)[a-z0-9_.-]+/gi,"[redacted]").slice(0,900)
const ready=new Set(), created=new Set(), pending=new Map()
let current
const valid=t=>{try{return t.cwd && realpathSync(t.cwd)===cwd}catch{return false}}
const thread=t=>({ID:"claude:"+t.sessionId,Path:cwd,Title:(t.customTitle||t.summary||t.firstPrompt||"Claude Code").slice(0,100)})
const list=async()=> (await listSessions({dir:cwd,limit:80,includeWorktrees:false,includeProgrammatic:true})).filter(valid)
const text=m=>typeof m==="string"?m:(Array.isArray(m)?m.filter(c=>c.type==="text").map(c=>c.text).join("\n"):"")
const deny=message=>({behavior:"deny",message})
function permission(run,tool,input,opts){
 if(current!==run||run.abort.signal.aborted||opts.signal.aborted)return deny("This turn has ended")
 const desc=tool+"\n"+JSON.stringify(input,null,2)
 if(desc.length>24000)return deny("Too large to review. Request a smaller change.")
 const id=randomUUID()
 return new Promise(resolve=>{
  const finish=ok=>{
   if(!pending.delete(id))return
   opts.signal.removeEventListener("abort",stop)
   run.emit("resolved",{ID:id})
   resolve(ok?{behavior:"allow",updatedInput:input}:deny("User denied this action"))
  }
  const stop=()=>finish(false)
  pending.set(id,{run,finish})
  opts.signal.addEventListener("abort",stop,{once:true})
  run.emit("approval",{Request:{ID:id,Kind:tool==="Bash"?"command":"tool",Description:desc}})
 })
}
async function runTurn(run,body){
 const {id,sid,emit,abort}=run
 let state="failed",problem="",mid=randomUUID(),hasText=false
 emit("started")
 emit("user",{ID:randomUUID(),Text:body})
 try{
  const options={
   cwd,pathToClaudeCodeExecutable:binary,abortController:abort,
   ...(ready.has(id)?{resume:sid}:{sessionId:sid}),
   includePartialMessages:true,persistSession:true,permissionMode:"default",
   tools:["Read","Glob","Grep","Write","Edit","Bash"],strictMcpConfig:true,
   settingSources:["user"],canUseTool:(tool,input,opts)=>permission(run,tool,input,opts)
  }
  const q=query({prompt:body,options})
  run.query=q
  for await (const m of q){
   if(m.session_id&&m.session_id!==sid)throw Error("Claude session ID changed")
   if(m.type==="system"&&m.subtype==="init")ready.add(id)
   if(m.type==="stream_event"){
    if(m.event.type==="message_start")mid=randomUUID()
    const delta=m.event.delta
    if(delta?.type==="text_delta"&&delta.text){hasText=true;emit("assistant",{ID:mid,Delta:true,Text:delta.text})}
   }else if(m.type==="assistant"){
    const t=text(m.message.content)
    if(t){hasText=true;emit("assistant",{ID:mid,Text:t})}
    for(const c of m.message.content||[])if(c.type==="tool_use"){
     const file=c.name==="Write"||c.name==="Edit"
     emit(file?"file":"command",{ID:c.id,Text:c.name+"  "+String(c.input?.file_path||c.input?.command||c.input?.pattern||"").slice(0,12000)})
    }
    mid=randomUUID()
   }else if(m.type==="user"&&Array.isArray(m.message.content)){
    for(const c of m.message.content)if(c.type==="tool_result"){
     const value=text(c.content)
     if(value)emit("command",{ID:c.tool_use_id,Text:"\n"+value.slice(0,12000),Delta:true})
    }
   }else if(m.type==="result"){
    if(m.subtype==="success"&&!m.is_error){
     ready.add(id);state="completed"
     if(!hasText&&m.result)emit("assistant",{ID:mid,Text:m.result})
    }else problem=clean(m.errors?.join(" ")||m.result||m.subtype)
   }
  }
 }catch(e){problem=clean(e.message)}
 finally{
  for(const v of pending.values())if(v.run===run)v.finish(false)
  try{run.query?.close()}catch{}
  if(abort.signal.aborted){state="interrupted";problem=""}
  current=undefined
  emit("finished",{Status:state,Text:problem})
 }
}
async function handle(x){
 const id=x.thread
 switch(x.method){
 case "hello":return true
 case "list":return (await list()).map(thread)
 case "start":{
  const key="claude:"+randomUUID();created.add(key)
  return {ID:key,Path:cwd}
 }
 case "resume":{
  const t=(await list()).find(t=>thread(t).ID===id)
  if(!t)throw Error("所选 Claude 会话不在当前项目内")
  const history=await getSessionMessages(t.sessionId,{dir:cwd})
  ready.add(id)
  return {...thread(t),History:history.slice(-100).flatMap(m=>{
   const txt=text(m.message?.content)
   return txt?[{ID:m.uuid,Kind:m.type==="user"?"user":"assistant",Text:txt.slice(0,12000)}]:[]
  })}
 }
 case "send":{
  if(current||(!created.has(id)&&!ready.has(id)))throw Error("会话尚未恢复或有任务正在执行")
  const turn=randomUUID()
  current={id,turn,sid:id.slice(7),abort:new AbortController(),emit:(Kind,fields={})=>send({event:{Thread:id,Turn:turn,Kind,...fields}})}
  const run=current
  setImmediate(()=>runTurn(run,x.text))
  return turn
 }
 case "interrupt":{
  if(!current||current.id!==id||current.turn!==x.turn)throw Error("轮次已结束")
  current.abort.abort()
  return true
 }
 case "decide":{
  const v=pending.get(x.request)
  if(!v||v.run!==current||v.run.id!==id)throw Error("审批已失效")
  v.finish(x.allow===true);return true
 }
 default:throw Error("未知请求")
 }
}
const input=createInterface({input:process.stdin,crlfDelay:Infinity})
input.on("line",line=>{
 let x
 try{x=JSON.parse(line)}catch{return}
 handle(x).then(result=>send({seq:x.seq,result})).catch(e=>send({seq:x.seq,error:clean(e.message)}))
})
function shutdown(){current?.abort.abort();for(const v of pending.values())v.finish(false);setTimeout(()=>process.exit(0),500).unref()}
input.on("close",shutdown)
process.on("SIGTERM",shutdown)
