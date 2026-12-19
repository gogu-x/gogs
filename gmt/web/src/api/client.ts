import { projectId } from '../store/data'
import type { Command, CommandInput, Project, Server, Task, Player } from '../store/data'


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
  invalid:'请检查填写的参数和操作原因', invalid_target:'目标不存在或所属区服已变化，请刷新后重新选择',
  conflict:'记录已变更或编号重复，请刷新后重试', save_failed:'保存失败，请刷新后检查记录',
  catalog_mismatch:'节点上报的指令定义存在冲突，请检查各节点版本',
  invalid_scope:'当前指令不支持所选范围', unsupported_command:'目标执行端未注册该指令',
  invalid_table:'不支持重载此配置表，请选择指令说明中的表名', invalid_item:'请检查资源编号',
  node_unavailable:'目标节点暂不可用，请检查区服状态', authority_unavailable:'无法确定区服主节点，请检查节点状态',
  preview_changed:'预览已过期或执行目标有变化，请重新预览',
  unavailable:'服务暂时不可用',
}
async function request<T>(path: string, method='GET', payload?: unknown): Promise<T> {
  const res = await fetch('/api/v1/gmt/' + path, {
    method, headers: { 'Content-Type':'application/json', 'X-Project-ID':projectId, Authorization:'Bearer '+token },
    body:payload ? JSON.stringify(payload) : undefined, signal:AbortSignal.timeout(15000),
  })
  if(res.status===401&&path!=='exchange')logout()
  if (!res.ok) {
    const code = (await res.text()).trim()
    throw new Error(errors[code] || ('请求失败 HTTP ' + res.status + (/^[a-z_]+$/.test(code) ? ' · ' + code : '')))
  }
  return res.json()
}
const states: Record<string,Task['status']> = { pending:'待审批', rejected:'已驳回', completed:'已完成', failed:'执行失败', queued:'执行中', uncertain:'待核实', partial:'部分成功', expired:'已过期' }
const actions: Record<string,string> = { zone_update:'编辑区服', zone_create:'新增区服', open:'开服', maintenance:'维护', submit:'提交指令', approve:'通过审批', reject:'驳回任务', result:'指令执行结果', query:'查询指令', expired:'任务过期' }
function task(t:Task):Task {
  return {...t, rows:t.rows || [], status:states[t.status] ?? t.status, time:t.time ? new Date(t.time).toLocaleString() : ''}
}
export const gmtApi = {
  commands(){
    return request<{environment:string; commands:Command[]}>('commands')
  },
  preview(payload: CommandInput) {
    return request<Task>('preview','POST',payload).then(task)
  },
  query(payload: CommandInput & {preview:string}) {
    return request<Task>('query','POST',payload).then(task)
  },
  lookup(query:{account?:string;uids?:number[];sid:number}) {
    return request<Player[]>('lookup','POST',query)
  },
  async snapshot() {
    const p = await request<Project>('snapshot')
    if (p.id !== projectId) throw new Error('项目不匹配')
    p.tasks=(p.tasks || []).map(task)
    p.log=(p.log || []).map(e=>({...e,type:actions[e.type]??e.type,time:new Date(e.time).toLocaleString()}))
    return p
  },
  saveZone(zone:Server, reason:string, create:boolean) {
    return request<Server>(create?'servers':'servers/'+zone.id,create?'POST':'PUT',{...zone,reason})
  },
  submitTask(payload:CommandInput & {preview:string}) {
    return request<Task>('tasks','POST',payload).then(task)
  },
  approveTask(id:string){return request<Task>('tasks/'+encodeURIComponent(id)+'/approve','POST').then(task)},
  rejectTask(id:string){return request<Task>('tasks/'+encodeURIComponent(id)+'/reject','POST').then(task)},
}
