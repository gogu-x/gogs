import type { ReactNode } from 'react'
import { runInAction } from 'mobx'
import { Observer } from 'mobx-react-lite'
import { Button, Empty, Input, Pagination, Select, Table, Tooltip } from 'antd'
import type { TableColumnsType, TableProps } from 'antd'
import { ClockCircleOutlined, ReloadOutlined, SearchOutlined } from '@ant-design/icons'
import { fmt, scopeNames } from '../store/data'
import type { Player, LogEntry, Task } from '../store/data'
import type { Page, ConsoleModel } from '../store/model'

const searchLabels: Record<Page, string> = {
  zones:'搜索区服',
  commands: '搜索指令',
  players: '输入 UID，多个用逗号分隔',
  tasks: '搜索任务号、玩家、区服或指令',
  log: '搜索操作、对象、内容或原因',
}

function toolbar(c: ConsoleModel, counts: number[], logTypes: string[]) {
  const choose = (value: number) => runInAction(() => { c.filter = value; c.repage() })

  return <>
    <div className="dl-toolbar">
      <div className="dl-views" role="group" aria-label="记录范围">
        {c.tabs.map((label, i) =>
          <button key={label} type="button" aria-pressed={i === c.filter} onClick={() => choose(i)}>
            {label}<span>{fmt(counts[i])}</span>
          </button>)}
      </div>
      <div className="dl-filters filters">
        {c.page==='players' && <Select aria-label="查询方式" value={c.lookupBy} options={[{value:'uid',label:'UID'},{value:'account',label:'账号'}]} onChange={c.changeLookupBy}/>}
        <Input className="search" onPressEnter={()=>{if(c.page==='players')void c.lookup()}} prefix={<SearchOutlined />} allowClear
          placeholder={c.page==='players' && c.lookupBy==='account'?'输入完整账号':searchLabels[c.page]} aria-label={c.page==='players'?'查询内容':searchLabels[c.page]} value={c.query}
          onChange={e => c.changeQuery(e.target.value)} />
        {c.page === 'players' &&
          <Select className="zone" aria-label="区服筛选" value={c.zone} virtual={false}
            options={c.zoneOptions} onChange={value => runInAction(() => { c.zone = value; c.resetLookup() })} />}
        {c.page==='players' && <Button type="primary" loading={c.searching} onClick={c.lookup}>查询</Button>}
        {c.page === 'log' &&
          <Select className="dl-type" aria-label="操作类型" value={c.filter}
            options={['全部操作', ...logTypes].map((label, value) => ({ label, value }))} onChange={choose} />}
        <Tooltip title="重置筛选">
          <Button icon={<ReloadOutlined />} aria-label="重置筛选" onClick={() => c.clear()} />
        </Tooltip>
      </div>
    </div>
    {c.page === 'players' && c.selected.length > 0 &&
      <div className="dl-bulk bulk" role="group" aria-label="批量操作">
        <span>已选 <b>{c.selected.length}</b> 人</span>
        <Button type="primary" size="small" onClick={() => c.sendCommand()}>{c.p.approver ? '批量查询' : '批量发送指令'}</Button>
        <Button type="link" size="small" onClick={() => runInAction(() => { c.selected = [] })}>清空</Button>
      </div>}
  </>
}

type Field<T> = [label: string, width: number, value: (record: T) => ReactNode, align?: 'right']
interface Listing<T> {
  records: T[]
  rowKey: (record: T) => string | number
  fields: Field<T>[]
  inView: (record: T, filter: number) => boolean
  selection?: TableProps<T>['rowSelection']
  logTypes?: string[]
}

function listing<T extends object>(c: ConsoleModel, options: Listing<T>) {
  const {records, rowKey, fields, selection, inView, logTypes = []} = options
  const counts = c.tabs.map((_, i) => i === 0 ? records.length : records.filter(r => inView(r, i)).length)
  const rows = c.filter ? records.filter(r => inView(r, c.filter)) : records
  const current = Math.min(c.current, Math.max(1, Math.ceil(rows.length / c.size)))
  const start = (current - 1) * c.size
  const width = fields.reduce((sum, [, w]) => sum + w, selection ? 44 : 0)
  // Cells are rendered inside Ant Design, outside the parent MobX observer.
  const columns: TableColumnsType<T> = fields.map(([title, width, cell, align]) => ({
    title, width, key: title, align, fixed: title === '操作' ? 'end' : undefined,
    render: (_, row) => <Observer>{() => <>{cell(row)}</>}</Observer>,
  }))
  const filtered = !!(c.filter || c.query || c.zone)
  const emptyText = <Empty image={Empty.PRESENTED_IMAGE_SIMPLE}
    description={filtered ? '没有符合筛选条件的记录' : c.page === 'tasks' ? '暂无指令任务' : '暂无记录'}>
    {filtered && <Button onClick={() => c.clear()}>清除筛选</Button>}
    {c.page === 'tasks' && <Button type="link" onClick={() => c.go('commands')}>前往 GM 指令</Button>}
  </Empty>

  return <section className="dl-workspace">
    {toolbar(c, counts, logTypes)}
    {c.page==='players' && !c.results.length ? <Empty style={{padding:'64px 12px'}} description={c.lookupError || (c.searching?'正在查询…':c.searched?'未找到匹配的玩家':'按 UID 或完整账号查询玩家')} /> : <>
    <div className="dl-table scroll">
      <Table<T> columns={columns} rowKey={rowKey} dataSource={rows.slice(start, start + c.size)}
        pagination={false} locale={{ emptyText }} rowSelection={selection}
        tableLayout="fixed" scroll={{x: width}} size="small" />
    </div>
    <div className="dl-footer">
      <span aria-live="polite">
        {rows.length ? fmt(start + 1) + '–' + fmt(Math.min(start + c.size, rows.length)) + ' / ' : ''}
        共 {fmt(rows.length)} 条
      </span>
      <Pagination size="small" current={current} total={rows.length} pageSize={c.size}
        showLessItems showSizeChanger={rows.length > 10} pageSizeOptions={[10, 20, 50]}
        onChange={(page, size) => runInAction(() => {
          if (size === c.size) c.next(page)
          else { c.size = size; c.repage() }
        })} />
    </div>
  </>}
  </section>
}

function identity(label: string, id: number, go: () => void) {
  return <div className="dl-identity">
    <div>
      <button type="button" title={label} onClick={go}>{label}</button>
    </div>
    <span>UID {id}</span>
  </div>
}

function status(text: string, kind: 'ok' | 'warn' | 'off' | 'bad') {
  return <span className={'dl-status ' + kind}>{text}</span>
}

function clipped(value: string) {
  return <Tooltip title={value}><span className="dl-clip">{value}</span></Tooltip>
}

function players(c: ConsoleModel, records: Player[]) {
  return listing(c, {
    records,
    rowKey: a => a.uid,
    inView: (a, i) => a.available && a.online === (i === 1),
    fields: [
      ['玩家昵称 / UID', 157, a => identity(a.name || a.account, a.uid, () => c.showPlayer(a))],
      ['所属区服', 124, a => clipped(c.serverName(a.sid))],
      ['等级', 62, a => a.available?a.level:'—'],
      ['在线状态', 102, a => !a.available ? status('未取得角色','warn') : status(a.online ? '在线' : '离线', a.online ? 'ok' : 'off')],
      ['最近登录尝试', 146, a => <time>{a.last}</time>],
      ['操作', 138, a => <div className="dl-actions">
        <Button type="link" size="small" onClick={() => c.showPlayer(a)}>详情</Button>
        <Button type="link" size="small" onClick={() => c.sendCommand(a)}>{c.p.approver ? '查询指令' : '发送指令'}</Button>
      </div>, 'right'],
    ],
    selection: {
      columnWidth: 44,
      selectedRowKeys: c.selected.slice(),
      onChange: keys => runInAction(() => { c.selected = keys.map(Number) }),
      getCheckboxProps: a => ({'aria-label': '选择 ' + a.uid}),
      getTitleCheckboxProps: () => ({'aria-label': '选择本页'}),
    },
  })
}

function tasks(c: ConsoleModel, records: Task[]) {
  return listing(c, {
    records,
    rowKey: t => t.id,
    inView: (t, i) => t.status === c.tabs[i],
    fields: [
      ['任务编号', 160, t => <div className="dl-identity">
        <button type="button" onClick={() => c.viewTask(t)}>{t.id}</button>
        <time>{t.time}</time>
      </div>],
      ['指令', 190, t => clipped(t.command)],
      ['范围', 74, t => scopeNames[t.scope || 'player']],
      ['执行项', 72, t => fmt(t.rows.length)],
      ['操作原因', 200, t => clipped(t.reason)],
      ['任务状态', 112, t => status(t.status, t.status === '待审批' || t.status === '待核实' || t.status === '部分成功' ? 'warn' : t.status === '已完成' ? 'ok'
        : t.status === '执行失败' ? 'bad' : 'off')],
      ['操作', 100, t => <Button size="small" type="link" onClick={() => c.viewTask(t)}>
        {c.canReview(t) ? '审核' : '查看详情'}</Button>, 'right'],
    ],
  })
}

function logs(c: ConsoleModel, records: LogEntry[], logTypes: string[]) {
  return listing(c, {
    records, logTypes,
    rowKey: r => c.p.log.indexOf(r),
    inView: (r, i) => r.type === logTypes[i - 1],
    fields: [
      ['操作时间', 151, r => <time><ClockCircleOutlined /> {r.time}</time>],
      ['操作类型', 120, r => r.type],
      ['操作人', 106, r => clipped(r.operator || '—')],
      ['对象', 136, r => {
        const task = c.p.tasks.find(t => t.id === r.target)
        if (task) return <Button type="link" size="small" onClick={() => c.viewTask(task)}>{r.target}</Button>
        return clipped(r.target)
      }],
      ['操作内容', 224, r => clipped(r.detail)],
      ['操作原因', 190, r => clipped(r.reason)],
    ],
  })
}

export function Lists({c}: {c: ConsoleModel}) {
  const {p} = c
  const q = c.query.trim().toLowerCase()
  const match = (...values: (string | number)[]) => !q || values.some(v => String(v).toLowerCase().includes(q))
  switch (c.page) {
    case 'players':
      return players(c, c.results)
    case 'tasks':
      return tasks(c, p.tasks.filter(t => match(t.id, t.reason, t.command, t.time) || t.rows.some(r => match(r.uid || '', r.sid, r.executionId || '', r.sid ? c.serverName(r.sid) : ''))))
    case 'log': {
      const source = p.log
      return logs(c, source.filter(r => match(r.target, r.type, r.detail, r.time, r.reason, r.operator || '')),
        [...new Set(source.map(r => r.type))].sort())
    }
    default:
      return null
  }
}
