import { CheckCircleOutlined, ExclamationCircleOutlined, InfoCircleOutlined, TeamOutlined } from '@ant-design/icons'
import { Button, Drawer, Pagination } from 'antd'
import { observer } from 'mobx-react-lite'
import { useState, type ReactNode } from 'react'
import { fmt, modeNames, scopeNames, type Task } from '../store/data'
import type { ConsoleModel } from '../store/model'

function Group({title, info, children}: {title:string; info?:ReactNode; children: ReactNode}) {
  return <div className="gp-group">
    <div className="gp-group-title"><h3>{title}</h3>{info && <span>{info}</span>}</div>
    {children}
  </div>
}

function Note({warn = false, children}: {warn?:boolean; children:ReactNode}) {
  return <div className={warn ? 'gp-note gp-warning' : 'gp-note'}>
    {warn ? <ExclamationCircleOutlined /> : <InfoCircleOutlined />}
    <span>{children}</span>
  </div>
}

function playerDetails(c:ConsoleModel) {
  const {focus} = c
  if (!focus) return null
  return <>
    <div className="gp-profile">
      <div>
        <b>{focus.name || focus.account}</b>
        <span className={'gp-status' + (focus.online ? ' gp-online' : '')}>{!focus.available ? '未取得角色' : focus.online ? '在线' : '离线'}</span>
      </div>
      <span>UID {focus.uid}　·　{c.serverName(focus.sid)}</span>
    </div>
    <Group title="玩家信息">
      <dl className="gp-data">
        <dt>角色等级</dt><dd>{focus.available?focus.level:'未取得角色资料'}</dd>
        <dt>登录账号</dt><dd>{focus.account}</dd>
        <dt>最近登录尝试</dt><dd>{focus.last}</dd>
      </dl>
    </Group>
  </>
}

const resultLabels: Record<string,string> = {
  ok:'成功', queued:'待执行', sending:'已下发', uncertain:'待核实', conflict:'数据已变化', invalid_item:'道具编号无效',
  player_not_found:'角色尚未创建', invalid_balance:'余额不足', invalid:'参数无效', unsupported_command:'目标执行端未注册该指令',
  node_unavailable:'节点不可用', authority_unavailable:'未确定主节点', expired:'已过期', retry:'请求未完成',
  timeout:'请求超时', unavailable:'服务不可用', rejected:'已驳回', invalid_scope:'指令范围不匹配',
  invalid_reply:'无效回执', invalid_target:'目标无效', environment_mismatch:'环境不匹配', catalog_mismatch:'指令版本不匹配',
  not_authority:'非区服主节点', invalid_table:'配置表不支持重载',
}

function OnlineSummary({c, task}: {c: ConsoleModel; task: Task}) {
  const zones = new Map<number, {count: number; received: number; expected: number}>()
  for (const row of task.rows) {
    const detail = zones.get(row.sid) || {count:0, received:0, expected:0}
    detail.expected++
    if (row.result === 'ok' && row.output && /^\d+$/.test(row.output)) {
      detail.received++
      detail.count += Number(row.output)
    }
    zones.set(row.sid, detail)
  }
  const stats = [...zones.values()]
  const received = stats.some(z => z.received)
  const complete = received && stats.every(z => z.received === z.expected)
  const sum = task.total ?? stats.reduce((total, z) => total + z.count, 0)
  return <Group title={complete ? '在线人数' : '已响应节点在线人数'} info={zones.size + ' 个区服'}>
    {received && <strong className="gp-total">{fmt(sum)} 人</strong>}
    {!complete && <Note warn>{received ? '部分节点未返回有效人数。以上仅为已响应节点的合计。' : '没有节点返回有效人数，暂时无法统计。'}</Note>}
    <dl className="gp-data gp-zones">
      {[...zones].map(([sid, z]) => <div key={sid}>
        <dt>{c.serverName(sid)}</dt>
        <dd>{z.received}/{z.expected} 已响应　{z.received ? fmt(z.count) + ' 人' : '—'}</dd>
      </div>)}
    </dl>
  </Group>
}

function formatOutput(raw: string) {
  if (!raw.startsWith('{')) return raw
  try { return JSON.stringify(JSON.parse(raw), null, 2) } catch { return raw }
}

export const TaskDetails = observer(function TaskDetails({c, task, preview = false}: {
  c: ConsoleModel; task: Task; preview?: boolean
}) {
  const [page, setPage] = useState(1)
  const {rows, status, scope = 'player'} = task
  const start = (page - 1) * 20
  return <>
    <Group title={preview ? '确认操作' : task.id || '执行结果'} info={preview ? task.environment : status}>
      <dl className="gp-data">
        <dt>指令</dt><dd><code>{task.command}</code></dd>
        <dt>作用范围</dt><dd>{scopeNames[scope]}{task.mode && ' · ' + modeNames[task.mode]}</dd>
        {!preview && task.environment && <><dt>环境</dt><dd>{task.environment}</dd></>}
        {task.reason && <><dt>操作原因</dt><dd>{task.reason}</dd></>}
        {!preview && task.submitter && <><dt>提交人</dt><dd>{task.submitter}</dd></>}
        {!preview && task.approver && <><dt>审批人</dt><dd>{task.approver}</dd></>}
        {!preview && task.time && <><dt>提交时间</dt><dd>{task.time}</dd></>}
        {!!task.expiresAt && c.panel === '任务详情' && <><dt>到期时间</dt><dd>{new Date(task.expiresAt * 1000).toLocaleString()}</dd></>}
      </dl>
      {status === '待审批' && <Note warn>需由另一名具有本项目审批权限的管理员审核。</Note>}
      {preview && status !== '待审批' && <Note warn>提交后将进入执行队列，请核对指令参数和下方目标。</Note>}
      {!preview && rows.some(r => r.result === 'uncertain') && <Note warn>存在未确认的执行结果，系统不会自动重发。请核实后再操作。</Note>}
    </Group>
    {!preview && task.command === 'server.online' && <OnlineSummary c={c} task={task} />}
    <Group title={preview ? '执行目标' : '执行明细'} info={fmt(rows.length) + ' 项'}>
      <div className="gp-table"><table>
        <thead><tr><th>目标</th><th>{preview ? '环境' : '执行结果'}</th></tr></thead>
        <tbody>{rows.slice(start, start + 20).map(row => {
          const zone = c.server(row.sid)
          return <tr key={row.executionId || [row.sid, row.uid, row.node].join('/')}>
            <td>
              <b>{row.uid ? 'UID ' + row.uid : row.sid ? c.serverName(row.sid) : c.identity}</b>
              {!!row.uid && <span>{c.serverName(row.sid)}</span>}
              {row.node != null && <span>节点 {row.node}</span>}
              {row.expected != null && <span>预期余额 {row.expected}</span>}
              {row.executionId && !preview && <span title="执行编号">{row.executionId}</span>}
            </td>
            <td>{preview ? zone ? (zone.test ? '测试服' : '正式服') : task.environment || '—'
              : <><b className={row.result === 'ok' ? 'gp-positive' : ''}>
                {row.result ? resultLabels[row.result] || row.result : '—'}</b>
                {row.output && <pre>{formatOutput(row.output)}</pre>}</>}
            </td>
          </tr>
        })}</tbody>
      </table></div>
      <Pagination size="small" current={page} total={rows.length} pageSize={20}
        onChange={setPage} showSizeChanger={false} hideOnSinglePage />
    </Group>
  </>
})

export const Panel = observer(function Panel({ c }: { c: ConsoleModel }) {
  const { panel, focus, task } = c
  return <Drawer open={!!panel} rootClassName="gp-drawer" placement="right" size="min(536px, 100vw)"
    closable={{placement:'end'}} keyboard onClose={c.close} destroyOnHidden
    title={<div className="gp-heading">
      <div className="gp-icon">{focus ? <TeamOutlined /> : <CheckCircleOutlined />}</div>
      <div><span>{c.identity}</span><h2>{panel}</h2></div>
    </div>}>
    <div className="sheet">
      <div className="gp-scroll">
        {focus && playerDetails(c)}
        {task && <TaskDetails c={c} task={task} />}
      </div>
      {c.error && <div className="gp-error" role="alert"><ExclamationCircleOutlined />{c.error}</div>}
      <div className="sheetEnd">
        <Button onClick={c.close}>关闭</Button>
        {focus && <Button type="primary" onClick={() => c.sendCommand(focus)}>{c.p.approver ? '查询指令' : '发送指令'}</Button>}
        {panel === '任务详情' && task && c.canReview(task) && <>
          <Button danger onClick={() => c.resolve(task,true)}>驳回</Button>
          <Button type="primary" onClick={() => c.resolve(task)}>通过并执行</Button>
        </>}
      </div>
    </div>
  </Drawer>
})
