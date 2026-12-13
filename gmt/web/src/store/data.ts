export interface Server {
  pending?:boolean
  id: number
  name: string
  test: boolean
  open:boolean
  nodes:number
  online:number
  version:number
  rule:number|null
  endpoint:string
}
export interface Player {
  available:boolean
  uid: number
  account: string
  name: string
  sid: number
  level: number
  last: string
  online: boolean
}
export interface LogEntry {
  time: string
  type: string
  target: string
  detail: string
  reason: string
}
export interface Task {
  id: string
  time: string
  rows: { uid: number; sid: number; result?: string; output?: string; expected?:number }[]
  command: string
  reason: string
  status: '执行中' | '待审批' | '已完成' | '已驳回' | '执行失败' | '待核实'
}
export interface Project {
  username?:string
  id: string
  name: string
  enabled: boolean
  approver:boolean
  servers: Server[]
  log: LogEntry[]
  tasks: Task[]
}

export const fmt = (n:number) => n.toLocaleString('en-US')
export const pad = (n:number) => String(n).padStart(2, '0')
export let projectId = ''
export async function loadIdentity() {
  const response = await fetch('/api/v1/gmt/project', { signal: AbortSignal.timeout(10000) })
  if (!response.ok) throw new Error('项目读取失败')
  const { id } = await response.json()
  const expected = new URLSearchParams(location.search).get('project')?.trim().toUpperCase()
  if (!id || (expected && expected !== id)) throw new Error('项目与当前 GMT 服务不匹配，请检查项目中心的 GMT 地址')
  projectId = id
}
export function loadProject():Project {
  return {id:projectId,name:projectId,enabled:true,approver:false,servers:[],tasks:[],log:[]}
}
