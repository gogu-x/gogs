import { useEffect, useRef, useState } from 'react'
import { observer } from 'mobx-react-lite'
import { Alert, Button, Card, Checkbox, Empty, Input, Modal, Segmented, Select, Space, Spin, Tag } from 'antd'
import { CodeOutlined, EyeOutlined, SearchOutlined, TeamOutlined } from '@ant-design/icons'
import { gmtApi } from '../api/client'
import { modeNames, scopeNames, type Command, type CommandInput, type Player, type Scope, type Task } from '../store/data'
import type { ConsoleModel } from '../store/model'
import { TaskDetails } from './Panel'
import '../styles/commands.css'

type Catalog = Awaited<ReturnType<typeof gmtApi.commands>>
type Selection = { c: ConsoleModel; players: Player[]; change: (values: Player[]) => void }

const PlayerPicker = observer(function PlayerPicker({c, players, change}: Selection) {
  const choices = new Map(players.map(row => [row.uid, row]))
  for (const row of c.results) choices.set(row.uid, row)
  return <>
    <div className="gm-search">
      <Select aria-label="查询方式" value={c.lookupBy} options={[{value:'uid', label:'UID'}, {value:'account', label:'账号'}]}
        onChange={c.changeLookupBy} />
      <Input aria-label="查询内容" placeholder={c.lookupBy === 'uid' ? '多个 UID 用逗号分隔' : '完整账号'}
        value={c.query} onChange={e => c.changeQuery(e.target.value)} onPressEnter={c.lookup} allowClear />
      <Button aria-label="查找玩家" icon={<SearchOutlined />} loading={c.searching} onClick={c.lookup} />
    </div>
    {c.lookupError && <Alert type="error" title={c.lookupError} />}
    {choices.size ? <>
      <div className="gm-stats">
        <span>已选 {players.length} 人</span>
        <Button type="link" size="small" onClick={() => change([...choices.values()])}>全选</Button>
        <Button type="link" size="small" onClick={() => change([])}>清空</Button>
      </div>
      <Checkbox.Group className="gm-choices" value={players.map(p => p.uid)}
        onChange={ids => change(ids.map(id => choices.get(Number(id))!))}>
        {[...choices.values()].map(p => <Checkbox key={p.uid} value={p.uid}>
          <b>{p.name || p.account}</b>　UID {p.uid}<small>{c.serverName(p.sid)}</small>
        </Checkbox>)}
      </Checkbox.Group>
    </> : <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description={c.searched ? '没有找到玩家' : '查找后勾选目标玩家'} />}
  </>
})

function validate(cmd: Command | undefined, args: string[], line: string) {
  if (new TextEncoder().encode(line).length > 512 || /[\r\n\0]/.test(line)) return '请输入单行指令，最多 512 字节'
  if (!cmd) return
  if (args.length > cmd.params.length) return '指令参数过多'
  for (const [i, param] of cmd.params.entries()) {
    const value = args[i]
    if (!value) {
      if (param.required || args.slice(i+1).some(Boolean)) return '请填写' + param.title
      continue
    }
    if (/\s/.test(value)) return param.title + '不能包含空白字符'
    if (param.type === 'string') continue
    const limit = param.type === 'int32' ? 2n ** 31n : 2n ** 63n
    if (!/^[+-]?\d+$/.test(value) || BigInt(value) < -limit || BigInt(value) >= limit) {
      return param.title + '必须是有效的 ' + param.type + ' 整数'
    }
  }
}

const CommandForm = observer(function CommandForm({c, catalog}: {c: ConsoleModel; catalog: Catalog}) {
  const commands = (catalog.commands ?? []).filter(cmd => !c.p.approver || cmd.readOnly)
  const first = commands.find(cmd => c.targets.length ? cmd.scopes.includes('player') : cmd.name === 'server.online') || commands[0]
  const startManual = !first || (!c.p.approver && c.targets.length > 0 && !first.scopes.includes('player'))
  const [name, setName] = useState(first?.name)
  const [params, setParams] = useState<string[]>([])
  const [raw, setRaw] = useState<string | null>(startManual ? '' : null)
  const [scope, setScope] = useState<Scope>(startManual ? 'player' : first.scopes[0])
  const [players, setPlayers] = useState<Player[]>(() => c.targets.slice())
  const [servers, setServers] = useState<number[]>([])
  const [reason, setReason] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [review, setReview] = useState<{task:Task; input:CommandInput & {preview:string}}>()
  const mounted = useRef(false)
  useEffect(() => {
    mounted.current = true
    return () => { mounted.current = false }
  }, [])
  if (!first && c.p.approver) return <Empty description="当前身份没有可用的只读指令" />

  const line = (raw ?? [name, ...params].join(' ')).trim()
  const [verb, ...args] = line.split(/\s+/)
  const cmd = commands.find(x => x.name === verb)
  const manual = raw != null && !cmd && !c.p.approver
  const allowed = !!verb && (manual || cmd?.scopes.includes(scope))
  const readOnly = cmd?.readOnly
  const unit = cmd?.mode === 'once' ? '当前项目'
    : scope === 'player' ? players.length + ' 位玩家'
    : scope === 'global' ? '全部区服' : servers.length + ' 个区服'

  function selectCommand(command: string) {
    const next = commands.find(x => x.name === command)
    setName(command)
    if (next) setScope(next.scopes[0])
    else if (cmd) setScope('player')
    setParams([])
    setReason('')
    setError('')
  }

  async function preview() {
    setError('')
    if (busy) return
    if (!allowed) return setError('请选择当前身份可执行的指令和作用范围')
    const invalid = validate(cmd, raw == null ? params : args, line)
    if (invalid) return setError(invalid)
    if (scope === 'player' && !players.length) return setError('请查找并勾选目标玩家')
    if (scope === 'player' && players.length > 500) return setError('每次最多选择 500 位玩家')
    if (scope === 'player' && players.some(p => !Number.isSafeInteger(p.uid))) return setError('玩家 UID 超出浏览器安全整数范围')
    if (scope === 'server' && !servers.length) return setError('请至少选择一个区服')
    if (!readOnly && !reason.trim()) return setError('请填写操作原因或工单号')
    const input: CommandInput = {scope, command:line, reason:readOnly ? '' : reason.trim()}
    if (scope === 'server') input.servers = servers.slice()
    if (scope === 'player') input.rows = players.map(({uid,sid}) => ({uid,sid}))
    setBusy(true)
    try {
      const task = await gmtApi.preview(input)
      if (!mounted.current) return
      if (!task.preview) throw new Error('服务未返回预览凭证，请重新预览')
      const confirmed = {...input, preview:task.preview}
      if (readOnly) {
        const result = await gmtApi.query(confirmed)
        if (mounted.current) c.viewQuery(result)
      } else {
        setReview({task, input:confirmed})
      }
    } catch (e) { setError((e as Error).message) }
    finally { setBusy(false) }
  }

  async function submit() {
    if (!review || busy || c.p.approver) return
    setBusy(true)
    try {
      const task = await gmtApi.submitTask(review.input)
      if (mounted.current) {
        c.go('tasks')
        c.flash(task.status === '待审批' ? '已提交审批' : '已提交执行')
      }
      void c.syncFromServer()
    } catch (e) {
      setError((e as Error).message + '。若未收到回执，请先到指令任务核实，避免重复提交。')
      setReview(undefined)
    } finally { setBusy(false) }
  }

  return <section className="gm-console">
    <div className="gm-columns" inert={busy}>
      <Card title={<Space><CodeOutlined />指令内容</Space>}
        extra={first && <Segmented options={['表单', '文本']} value={raw == null ? '表单' : '文本'} onChange={v => {
          if (v === '文本') setRaw(line)
          else {
            if (cmd) { setName(cmd.name); setParams(args) }
            else selectCommand(first.name)
            setRaw(null)
          }
          setError('')
        }} />}>
        <div className="gm-stack">
          {raw == null ? <Select aria-label="选择指令" value={name} onChange={selectCommand} virtual={false}
            showSearch={{optionFilterProp:'label'}} options={commands.map(x => ({value:x.name, label:x.title + ' · ' + x.name}))} />
            : <Input autoFocus aria-label="游戏服指令" value={raw} placeholder="请输入指令和参数，以空格分隔" onChange={e => {
              const next = e.target.value.trim().split(/\s+/)[0]
              if (next !== verb) selectCommand(next)
              setRaw(e.target.value)
              setError('')
            }} />}
          {cmd ? <>
            <div className="gm-help">
              <div><Tag color={readOnly ? 'cyan' : 'gold'}>{readOnly ? '只读查询' : '写入变更'}</Tag>{modeNames[cmd.mode]}</div>
              <p>{cmd.description}</p>
            </div>
            {raw == null ? cmd.params.map((p,i) => <label key={p.name} className="gm-field">
              <span>{p.title}{!p.required && '（选填）'}</span>
              <Input value={params[i] ?? ''} placeholder={p.type === 'string' ? '请输入' + p.title : '请输入整数'} onChange={e => {
                const copy = [...params]
                copy[i] = e.target.value.trim()
                setParams(copy)
                setError('')
              }} />
            </label>) : <code className="gm-syntax">{cmd.name} {cmd.params.map(p => p.required ? '<'+p.title+'>' : '['+p.title+']').join(' ')}</code>}
          </> : manual ? <Alert type="warning" showIcon
            title={'目录外指令按写入处理 · ' + modeNames[scope === 'player' ? 'per_player' : 'per_node']}
            description="由目标执行端校验指令。若未注册，执行结果将返回 unsupported_command。" />
            : <Alert type="warning" showIcon title="请填写已授权的只读指令名称" />}
          {(manual || cmd && !readOnly) && <label className="gm-field">
            <span>操作原因</span>
            <Input.TextArea value={reason} onChange={e => { setReason(e.target.value); setError('') }}
              maxLength={120} rows={2} placeholder="请填写原因或工单号" />
          </label>}
          {c.p.approver && <p className="gm-hint">审批员仅可执行只读查询。</p>}
        </div>
      </Card>
      <Card title={<Space><TeamOutlined />执行目标</Space>} extra={<Tag>{c.p.id} · {catalog.environment}</Tag>}>
        <div className="gm-stack">
          <Segmented block options={(['player','server','global'] as Scope[]).map(v => ({
            label:scopeNames[v], value:v, disabled:!manual && !cmd?.scopes.includes(v)
          }))} value={scope} onChange={v => { setScope(v); setError('') }} />
          {scope === 'player' && <PlayerPicker c={c} players={players} change={rows => { setPlayers(rows); setError('') }} />}
          {scope === 'server' && <>
            <Select mode="multiple" virtual={false} allowClear placeholder="搜索区服名称或编号，可多选" aria-label="目标区服"
              showSearch={{optionFilterProp:'label'}} value={servers} onChange={ids => { setServers(ids); setError('') }}
              options={c.p.servers.map(z => ({value:z.id, label:c.serverName(z.id) + (z.test ? ' · 测试服' : ' · 正式服')}))} />
            <p className="gm-hint">选择一个或多个区服。{(manual || cmd?.scopes.includes('global')) && '需覆盖当前环境的所有区服时，请选「全服」。'}</p>
          </>}
          {scope === 'global' && <Alert showIcon type={readOnly ? 'info' : 'warning'}
            title={cmd?.mode === 'once' ? '当前项目执行一次' : '覆盖当前环境的全部区服'}
            description={readOnly ? '仅查询数据，结果按实际回执展示。' : '提交前请逐项核对预览中的目标，提交后按批准的范围执行。'} />}
        </div>
      </Card>
    </div>
    {error && <Alert role="alert" showIcon type="error" title={error} />}
    <div className="gm-run">
      <div><small>{scopeNames[scope]} · {unit}</small><code>{line || '—'}</code></div>
      <Button type="primary" loading={busy && !review} disabled={!allowed || busy} icon={readOnly ? <SearchOutlined /> : <EyeOutlined />}
        onClick={preview}>{readOnly ? '立即查询' : '预览指令'}</Button>
    </div>
    {review && <Modal open title={'指令预览 · ' + c.p.id} rootClassName="gp-drawer" width={560}
      styles={{body:{maxHeight:'64dvh', overflow:'auto'}}}
      okText={review.task.status === '待审批' ? '提交审批' : '确认提交'} cancelText="返回修改" confirmLoading={busy}
      cancelButtonProps={{disabled:busy}} onCancel={() => { if (!busy) setReview(undefined) }} onOk={submit}>
      <TaskDetails c={c} task={review.task} preview />
    </Modal>}
  </section>
})

export const Commands = observer(function Commands({c}: {c: ConsoleModel}) {
  const [catalog, setCatalog] = useState<Catalog>()
  const [error, setError] = useState('')
  const [attempt, setAttempt] = useState(0)
  useEffect(() => {
    let ignore = false
    gmtApi.commands().then(data => { if (!ignore) setCatalog(data) })
      .catch(e => { if (!ignore) setError(e.message) })
    return () => { ignore = true }
  }, [attempt])
  if (error) return <Alert type="error" title={error} action={<Button onClick={() => { setError(''); setAttempt(attempt+1) }}>重试</Button>} />
  return catalog ? <CommandForm c={c} catalog={catalog} /> : <Spin tip="正在载入指令目录"><div style={{height:240}} /></Spin>
})
