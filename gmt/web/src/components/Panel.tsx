import { CheckCircleOutlined, ExclamationCircleOutlined, InfoCircleOutlined, TeamOutlined, SendOutlined } from '@ant-design/icons'
import { Button, Drawer, Input } from 'antd'
import { observer } from 'mobx-react-lite'
import type { ReactNode } from 'react'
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
  ok:'已执行', queued:'待执行', sending:'已下发', uncertain:'待核实', conflict:'数据已变化', invalid_item:'道具编号无效',
  player_not_found:'角色尚未创建', invalid_balance:'余额不足', invalid:'参数无效', unsupported_command:'游戏服不支持此指令',
}

function targetsTable(c: ConsoleModel, rows: {uid:number; sid:number; result?:string; output?:string; expected?:number}[]) {
  return <Group title="目标玩家" info={rows.length + ' 人'}>
    <div className="gp-table"><table>
      <thead><tr><th>玩家 UID / 区服</th><th>执行结果</th></tr></thead>
      <tbody>{rows.map(row => <tr key={row.uid}>
        <td><b>{row.uid}</b><span>{c.serverName(row.sid)}</span>
          {row.expected != null && <span>预期余额 {row.expected}</span>}</td>
        <td>{row.result ? (resultLabels[row.result] ?? row.result) : '待提交'}
          {row.output && <span style={{whiteSpace:'pre-wrap',overflowWrap:'anywhere'}}>{row.output}</span>}</td>
      </tr>)}</tbody>
    </table></div>
  </Group>
}

function commandSummary(command:string, reason:string) {
  return <dl className="gp-data">
    <dt>指令</dt><dd><code>{command}</code></dd>
    <dt>操作原因</dt><dd>{reason}</dd>
  </dl>
}

function commandForm(c:ConsoleModel) {
  const {preview, targets, form} = c
  const review = targets.some(a => !c.server(a.sid)?.test)
  return <>
    <Group title={preview ? '核对指令' : '游戏服指令'} info={preview ? '第 2 步 / 共 2 步' : '第 1 步 / 共 2 步'}>
      {preview ? commandSummary(form.command.trim(),form.reason.trim()) : <>
        <Input aria-label="游戏服指令" autoFocus value={form.command} placeholder="输入指令和参数，如 player.info"
          onChange={e => form.command = e.target.value} />
        <div className="gp-caption">参数用空格分隔。每名玩家分别执行同一条指令。</div>
      </>}
      <Note warn={review}>{review ? '包含正式服玩家，整批提交审批后执行。' : '仅已确认的测试节点可免审批。'}</Note>
    </Group>
    {targetsTable(c, targets)}
  </>
}

function taskDetail(c:ConsoleModel) {
  const {task} = c
  return task && <>
    <Group title={task.id} info={task.status}>
      <div className="gp-caption">提交时间　{task.time}</div>
      {commandSummary(task.command,task.reason)}
      {task.status === '待审批' && <Note warn>需由另一名具有本项目审批权限的管理员审核。</Note>}
      {task.rows.some(r => r.result === 'uncertain') && <Note warn>部分玩家的执行结果未确认，系统不会自动重发。请核实后再操作。</Note>}
      {task.status === '执行失败' && <Note warn>部分角色未执行成功，请核对下方逐人结果。</Note>}
    </Group>
    {targetsTable(c,task.rows)}
  </>
}

function panelBody(c: ConsoleModel) {
  switch(c.panel) {
    case '玩家详情': return playerDetails(c)
    case '任务详情': return taskDetail(c)
    case '发送指令': return commandForm(c)
    default: return null
  }
}

function actions(c: ConsoleModel) {
  const { panel, focus, task, preview } = c
  if (panel === '玩家详情') {
    return !c.p.approver && focus && <Button type="primary" onClick={() => c.sendCommand(focus)}>发送指令</Button>
  }
  if (panel === '任务详情') {
    return c.p.approver && task?.status === '待审批' && <>
      <Button danger onClick={() => c.resolve(task,true)}>驳回</Button>
      <Button type="primary" onClick={() => c.resolve(task)}>通过并执行</Button>
    </>
  }
  return <Button htmlType="submit" loading={c.submitting} type="primary">{preview ? '确认提交' : '预览指令'}</Button>

}

export const Panel = observer(function Panel({ c }: { c: ConsoleModel }) {
  const { panel, preview, form } = c
  const detail = panel === '玩家详情' || panel === '任务详情'
  const symbol = panel === '玩家详情' ? <TeamOutlined /> : preview ? <CheckCircleOutlined /> : <SendOutlined />
  return <Drawer open={!!panel} rootClassName="gp-drawer" placement="right" size="min(508px, 100vw)"
    closable={{placement:'end'}} keyboard onClose={c.close} destroyOnHidden
    title={<div className="gp-heading">
      <div className="gp-icon">{symbol}</div>
      <div><span>{c.identity}</span><h2>{preview ? '确认指令' : panel}</h2></div>
    </div>}>
    {panel && <form className="sheet" onSubmit={e => {
      e.preventDefault()
      if (!detail) c.save()
    }}>
      <div className="gp-scroll" key={panel + String(preview)}>
        {panelBody(c)}
        {panel === '发送指令' && !preview && <Group title="操作原因" info="必填">
          <Input.TextArea aria-label="操作原因" value={form.reason} onChange={e => form.reason = e.target.value}
            maxLength={120} rows={3} showCount placeholder="请填写原因或工单号" />
        </Group>}
      </div>
      {c.error && <div className="gp-error" role="alert"><ExclamationCircleOutlined />{c.error}</div>}
      <div className="sheetEnd">
        <Button onClick={() => { if (preview) c.preview = false; else c.close() }}>
          {preview ? '返回修改' : '关闭'}
        </Button>
        {actions(c)}
      </div>
    </form>}
  </Drawer>
})

