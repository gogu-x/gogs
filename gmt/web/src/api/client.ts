import { projectId } from '../store/data'
import type { Project, Server, Task, Player } from '../store/data'


let token = ''
const key=()=> 'gmt:'+projectId
export function logout(){sessionStorage.removeItem(key());location.reload()}
export async function authorize(){
  const code=new URLSearchParams(location.hash.slice(1)).get('sso')
  if(code){
    history.replaceState(null,'',location.pathname+location.search)
    sessionStorage.removeItem(key())
    token=code
    const result=await request<{token:string}>('exchange','POST')
    sessionStorage.setItem(key(),result.token)
  }
  token=sessionStorage.getItem(key())||''
  return !!token
}
const errors: Record<string,string> = {
  platform_unavailable:'账号平台暂不可用，请检查项目凭证与连接', narrow_query:'匹配过多，请指定区服',
  unauthorized:'凭证无效，请重新登录', forbidden:'当前身份没有此操作权限', project_mismatch:'当前项目与 GMT 服务不匹配',
  invalid:'请检查填写的参数和操作原因', invalid_target:'角色或所属区服已变化，请刷新',
  conflict:'记录已变更或编号重复，请刷新后重试', save_failed:'保存失败，请刷新后检查记录',
}
async function request<T>(path: string, method='GET', payload?: unknown): Promise<T> {
  const res = await fetch('/api/v1/gmt/' + path, {
    method, headers: { 'Content-Type':'application/json', 'X-Project-ID':projectId, Authorization:'Bearer '+token },
    body:payload ? JSON.stringify(payload) : undefined, signal:AbortSignal.timeout(15000),
  })
  if(res.status===401&&path!=='exchange')logout()
  if (!res.ok) throw new Error(errors[(await res.text()).trim()] || '请求失败 HTTP '+res.status)
  return res.json()
}
const states: Record<string,Task['status']> = { pending:'待审批', rejected:'已驳回', completed:'已完成', failed:'执行失败', queued:'执行中', uncertain:'待核实' }
const actions: Record<string,string> = { zone_update:'编辑区服', zone_create:'新增区服', open:'开服', maintenance:'维护', submit:'提交指令', approve:'通过审批', reject:'驳回任务', result:'角色执行结果' }
function task(t:Task):Task {
  return {...t, status:states[t.status] ?? t.status, time:new Date(t.time).toLocaleString()}
}
export const gmtApi = {
  lookup(query:{account?:string;uids?:number[];sid:number}) {
    return request<Player[]>('lookup','POST',query)
  },
  async snapshot() {
    const p = await request<Project>('snapshot')
    if (p.id !== projectId) throw new Error('项目不匹配')
    p.tasks=p.tasks.map(task)
    p.log=p.log.map(e=>({...e,type:actions[e.type]??e.type,time:new Date(e.time).toLocaleString()}))
    return p
  },
  saveZone(zone:Server, reason:string, create:boolean) {
    return request<Server>(create?'servers':'servers/'+zone.id,create?'POST':'PUT',{...zone,reason})
  },
  submitTask(payload:{rows:{uid:number;sid:number}[];command:string;reason:string}) {
    return request<Task>('tasks','POST',payload).then(task)
  },
  approveTask(id:string){return request<Task>('tasks/'+encodeURIComponent(id)+'/approve','POST').then(task)},
  rejectTask(id:string){return request<Task>('tasks/'+encodeURIComponent(id)+'/reject','POST').then(task)},
}
