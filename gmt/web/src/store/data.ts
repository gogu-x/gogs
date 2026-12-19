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
  operator?: string
}
export type Scope = 'player' | 'server' | 'global'
export type Mode = 'per_player' | 'per_server' | 'per_node' | 'once'
export const scopeNames: Record<Scope, string> = { player:'玩家', server:'区服', global:'全服' }
export const modeNames: Record<Mode, string> = { per_player:'每位玩家一次', per_server:'每个区服一次', per_node:'每个节点一次', once:'整个项目一次' }
export interface Command {
  name: string
  title: string
  description: string
  scopes: Scope[]
  mode: Mode
  params: { name: string; title: string; type: 'int32' | 'int64' | 'string'; required: boolean }[]
  readOnly: boolean
  needApprove: boolean
  permission: string
}
export interface CommandInput {
  scope: Scope
  command: string
  rows?: Pick<Player, 'uid'|'sid'>[]
  servers?: number[]
  reason: string
}
export interface Execution {
  uid?: number
  sid: number
  node?: number
  executionId?: string
  result?: string
  output?: string
  expected?: number
}
export interface Task {
  id: string
  time: string
  rows: Execution[]
  command: string
  reason: string
  status: '执行中' | '待审批' | '已完成' | '已驳回' | '执行失败' | '待核实' | '部分成功' | '已过期'
  scope?: Scope
  mode?: Mode
  environment?: string
  submitter?: string
  approver?: string
  expiresAt?: number
  preview?: string
  total?: number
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
