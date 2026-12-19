import { makeAutoObservable, runInAction } from 'mobx'
import { gmtApi } from '../api/client'
import { loadProject, pad } from './data'
import type { Player, Project, Task } from './data'

export type Page = 'zones' | 'players' | 'commands' | 'tasks' | 'log'
type DialogName = '玩家详情' | '任务详情' | '查询结果'
const tabs: Record<Page, string[]> = {
  zones: [],
  commands: [],
  players: ['查询结果', '在线', '离线'],
  tasks: ['全部任务', '待审批', '执行中', '已完成', '已驳回', '执行失败', '待核实', '部分成功', '已过期'],
  log: ['全部记录'],
}

export class ConsoleModel {
  p: Project = loadProject()
  onlineMode = false
  page: Page = 'zones'
  query = ''
  filter = 0
  zone = 0
  current = 1
  size = 10
  results: Player[] = []
  lookupBy: 'uid' | 'account' = 'uid'
  searching = false
  searched = false
  lookupError = ''
  private lookupId = 0
  selected: number[] = []
  panel: DialogName | '' = ''
  targets: Player[] = []
  error = ''
  notice = ''
  task: Task | null = null
  private resetTimer?: number

  constructor() {
    makeAutoObservable(this, {}, { autoBind: true })
  }

  async syncFromServer() {
    try {
      const snap = await gmtApi.snapshot()
      runInAction(() => {
        this.p = snap
        this.onlineMode = true
        this.error=""
      })
    } catch (e) {
      runInAction(() => {
        this.onlineMode = false
        this.error=(e as Error).message
      })
    }
  }

  get identity() { return this.p.id + ' · ' + this.p.name }
  get tabs() { return tabs[this.page] }
  get zoneOptions() { return [{ value: 0, label: '全部区服' }, ...this.p.servers.map((s) => ({ value: s.id, label: this.serverName(s.id) }))] }
  get focus(): Player | undefined { return this.targets[0] }
  get pending() { return this.p.tasks.filter((t) => t.status === '待审批').length }

  go(page: Page) {
    this.close()
    this.page = page
    this.clear()
    window.scrollTo(0, 0)
  }
  resetLookup() {
    this.lookupId++
    this.results = []
    this.lookupError = ''
    this.searched = this.searching = false
    this.repage()
  }
  changeLookupBy(by: 'uid' | 'account') {
    this.lookupBy = by
    this.query = ''
    this.resetLookup()
  }
  changeQuery(value: string) {
    this.query = value
    if (this.page === 'players' || this.page === 'commands') this.resetLookup()
    else this.repage()
  }
  async lookup() {
    const text = this.query.trim()
    this.resetLookup()
    this.filter = 0
    if (!text) { this.lookupError='请输入 UID 或完整账号'; return }
    const uids = text.split(/[,，\s]+/).map(Number)
    if (this.lookupBy==='uid' && (uids.length>50 || uids.some(uid => !Number.isSafeInteger(uid) || uid<1) || !/^[0-9,，\s]+$/.test(text))) {
      this.lookupError='请输入有效 UID，最多 50 个，用逗号或空格分隔'
      return
    }
    const id = this.lookupId
    this.searching = true
    try {
      const rows = await gmtApi.lookup(this.lookupBy==='uid'?{uids,sid:this.zone}:{account:text,sid:this.zone})
      runInAction(() => {
        if (id !== this.lookupId) return
        this.results = rows
        this.searched = true
      })
    } catch (e) {
      runInAction(() => { if (id===this.lookupId) this.lookupError=(e as Error).message })
    } finally {
      runInAction(() => { if (id===this.lookupId) this.searching=false })
    }
  }
  clear() { this.resetLookup(); this.filter = 0; this.zone = 0; this.query = ''; this.repage() }
  repage() { this.current = 1; this.selected = [] }
  next(n: number) { this.current = n; this.selected = [] }
  server(id: number) { return this.p.servers.find((s) => s.id === id) }
  serverName(id: number) { return 'S' + pad(id) + ' · ' + (this.server(id)?.name ?? '未知区服') }
  open(panel: DialogName, targets: Player[] = []) {
    this.close()
    this.panel = panel
    this.targets = targets
  }
  close() { this.panel = ''; this.error = ''; this.targets = []; this.task = null }
  showPlayer(a: Player) { this.open('玩家详情', [a]) }
  sendCommand(a?: Player) {
    const list = a ? [a] : this.results.filter((x) => this.selected.includes(x.uid))
    if (!list.length) return
    this.go('commands')
    this.targets = list
  }
  flash(msg: string) {
    window.clearTimeout(this.resetTimer)
    this.notice = msg
    this.resetTimer = window.setTimeout(() => { this.notice = '' }, 3200)
  }
  viewTask(t: Task) { this.open('任务详情'); this.task = t }
  viewQuery(t: Task) { this.open('查询结果'); this.task = t }
  canReview(t: Task) { return this.p.approver && t.status === '待审批' && this.p.username !== t.submitter }
  resolve(t: Task, reject = false) {
    if (!this.canReview(t)) return
    if (this.onlineMode) {
      const req = reject ? gmtApi.rejectTask(t.id) : gmtApi.approveTask(t.id)
      void req.then((updated) => {
        runInAction(() => {
          this.close()
          this.selected = []
          this.flash(updated.status)
        })
        void this.syncFromServer()
      }).catch((e: Error) => runInAction(() => { this.error = e.message }))
      return
    }
  }
}
