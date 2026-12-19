import { useEffect, useState, type ReactNode } from 'react'
import { observer } from 'mobx-react-lite'
import { Alert, App as AntApp, Avatar, Badge, Button, Drawer, Dropdown, Tooltip } from 'antd'
import {
  AuditOutlined, CloudServerOutlined, CodeOutlined, DownOutlined, FileTextOutlined,
  MenuFoldOutlined, MenuOutlined, MenuUnfoldOutlined, ReloadOutlined,
  TeamOutlined, ThunderboltOutlined, UserOutlined,
} from '@ant-design/icons'
import { fmt } from './store/data'
import type { ConsoleModel, Page } from './store/model'
import { Zones } from './components/Zones'
import { logout } from './api/client'
import { Card } from 'antd'
import { Panel } from './components/Panel'
import { Lists } from './components/Lists'
import { Commands } from './components/Commands'

const ListView = observer(Lists)
type Props = { c: ConsoleModel }

const links: Record<Page, [string, ReactNode, string]> = {
  zones: ['区服管理', <CloudServerOutlined />, '管理项目下全部区服的开放状态、维护与登录规则'],
  log: ['操作日志', <FileTextOutlined />, '查看区服操作、任务审批和执行记录'],
  players: ['玩家管理', <UserOutlined />, '按 UID 或完整账号查询玩家，再向目标区服发送指令'],
  commands: ['GM 指令', <CodeOutlined />, '选择玩家、区服或全服，查询实时数据或预览变更'],
  tasks: ['指令任务', <AuditOutlined />, '审批指令并查看各区服执行回执'],
}

function Logo({ size = 28 }: { size?: number }) {
  return (
    <svg width={size} height={size} viewBox="0 0 32 32" fill="none" aria-hidden="true">
      <path d="M16 1 31 10 16 19 1 10Z" fill="#5eead4" />
      <path d="M1 14 14 22v9L1 23z" fill="#ecfffb" />
      <path d="M31 14 18 22v9l13-8z" fill="#14b8a6" />
    </svg>
  )
}

const Navigation = observer(function Navigation({ c }: Props) {
  return (
    <header className="masthead work-header">
      <div className="mast-inner">
        <div className="wordmark">
          <Logo size={24} />
        </div>
        <nav className="crumbs" aria-label="当前位置">
          <span>GMT 游戏管理</span>
          <i>/</i>
          <span>{c.p.name}</span>
          <i>/</i>
          <b>{links[c.page][0]}</b>
        </nav>
        <div className="grow" />
        <span className="preview">
          <i />
          {'GMT 已连接'}
        </span>
        <Tooltip title="刷新数据">
          <button className="reset" aria-label="刷新数据" onClick={() => void c.syncFromServer()}>
            <ReloadOutlined />
          </button>
        </Tooltip>
        <Dropdown
          trigger={['click']}
          menu={{
            items: [
              { key: 'profile', label: c.p.approver?'审批员':'操作员', disabled: true },
              { key: 'reset', label: '退出登录', icon: <ReloadOutlined />, onClick: logout },
            ],
          }}
        >
          <button className="avatar" aria-label="管理菜单">
            <Avatar size={32}>GT</Avatar>
            <span className="who">
              <b>{c.p.username}</b>
              <small>{c.p.approver?'审批员':'操作员'}</small>
            </span>
            <DownOutlined />
          </button>
        </Dropdown>
      </div>
    </header>
  )
})

function RailBrand() {
  return (
    <div className="rail-brand">
      <Logo />
      <b className="rail-label">GMT 游戏管理</b>
    </div>
  )
}

const Kpis = observer(function Kpis({ c }: Props) {
  const { servers } = c.p
  const online = servers.reduce((total,s) => total+s.online,0)
  const tests = servers.filter((s) => s.test).length
  const items: [string, string, string, ReactNode, string][] = [
    ['运行节点', fmt(servers.reduce((total,s)=>total+s.nodes,0)), '来自游戏服心跳', <TeamOutlined />, 'teal'],
    ['当前在线', fmt(online), '全部区服', <ThunderboltOutlined />, 'green'],
    ['区服', fmt(servers.length), '正式 ' + (servers.length - tests) + ' · 测试 ' + tests, <CloudServerOutlined />, 'blue'],
    ['待审批任务', fmt(c.pending), c.pending ? '等待处理' : '全部处理完毕', <AuditOutlined />, 'amber'],
  ]
  return (
    <div className="kpis">
      {items.map(([label, value, hint, icon, tone]) => (
        <div key={label} className={'kpi kpi-' + tone}>
          <span className="kpi-icon">{icon}</span>
          <div>
            <small>{label}</small>
            <b>{value}</b>
            <em>{hint}</em>
          </div>
        </div>
      ))}
    </div>
  )
})

const ProjectMenu = observer(function ProjectMenu({ c, onNavigate, collapsed = false }: Props & { onNavigate?: () => void; collapsed?: boolean }) {
  const groups: [string, Page[]][] = [
    ['游戏管理', ['zones', 'players', 'commands', 'tasks']],
    ['审计', ['log']],
  ]
  return (
    <div className="rail-content">
      <div className="rail-project">
        <small>当前项目</small>
        <div className="rail-identity" title={c.identity}>
          <div className="stamp">{c.p.id.slice(0, 3)}</div>
          <div className="rail-name">
            <b>{c.p.name}</b>
            <span className={'state-dot' + (c.p.enabled ? '' : ' disabled')}>{c.p.enabled ? '运行中' : '已停用'}</span>
          </div>
        </div>
      </div>
      <nav className="rail-nav" aria-label="GMT 功能">
        {groups.map(([section, pages]) => (
          <div key={section} className="rail-group">
            <small>{section}</small>
            {pages.map((key) => (
              <Tooltip key={key} title={collapsed ? links[key][0] : null} placement="right">
                <button
                  aria-label={links[key][0]}
                  aria-current={c.page === key ? 'page' : undefined}
                  onClick={() => {
                    c.go(key)
                    onNavigate?.()
                  }}
                >
                  {links[key][1]}
                  <span className="rail-label">{links[key][0]}</span>
                  {key === 'tasks' && <Badge count={c.pending} size="small" />}
                </button>
              </Tooltip>
            ))}
          </div>
        ))}
      </nav>
    </div>
  )
})

const Workspace = observer(function Workspace({ c, showMenu }: Props & { showMenu: () => void }) {
  return (
    <>
      {!c.p.enabled && <Alert type="warning" showIcon title="项目已停用，所有区服暂停登录。" />}
      <div className="page-title">
        <div className="work-heading">
          <Button className="menu-trigger" aria-label="功能菜单" icon={<MenuOutlined />} onClick={showMenu} />
          <div>
            <small>{c.identity}</small>
            <h1>{links[c.page][0]}</h1>
            <p className="page-desc">{links[c.page][2]}</p>
          </div>
        </div>
        {c.page === 'players' && (
          <Button
            onClick={() => {
              c.go('tasks')
              c.filter = 1
            }}
            icon={<AuditOutlined />}
          >
            待审批任务 ({c.pending})
          </Button>
        )}
      </div>
      {c.page === 'players' && <Kpis c={c} />}
      {c.page === 'zones' ? <Zones c={c} /> : c.page === 'commands' ? <Commands c={c} /> : <ListView c={c} />}
    </>
  )
})

const WorkspaceLayout = observer(function WorkspaceLayout({ c }: Props) {
  const [collapsed, setCollapsed] = useState(false)
  const [menuOpen, setMenuOpen] = useState(false)
  useEffect(() => {
    const media = window.matchMedia('(min-width: 1000px)')
    const onResize = () => {
      if (media.matches) setMenuOpen(false)
    }
    media.addEventListener('change', onResize)
    return () => media.removeEventListener('change', onResize)
  }, [])
  return (
    <div className={collapsed ? 'workspace-shell is-compact' : 'workspace-shell'}>
      <aside className="work-rail">
        <RailBrand />
        {!menuOpen && <ProjectMenu c={c} collapsed={collapsed} />}
        <button className="rail-fold" aria-label={collapsed ? '展开侧栏' : '收起侧栏'} onClick={() => setCollapsed(!collapsed)}>
          {collapsed ? <MenuUnfoldOutlined /> : <><MenuFoldOutlined />收起侧栏</>}
        </button>
      </aside>
      <main>
        <Navigation c={c} />
        <article>
          <Workspace c={c} showMenu={() => setMenuOpen(true)} />
        </article>
      </main>
      {menuOpen && (
        <Drawer open placement="left" size={266} title={<RailBrand />} rootClassName="rail-drawer" styles={{ body: { padding: 0 } }} onClose={() => setMenuOpen(false)}>
          <ProjectMenu c={c} onNavigate={() => setMenuOpen(false)} />
        </Drawer>
      )}
    </div>
  )
})

const App = observer(function App({ c }: Props) {
  const { message } = AntApp.useApp()
  useEffect(() => {
    if (c.notice) void message.open({ key: 'feedback', content: c.notice, type: 'info' })
  }, [message, c.notice])
  return (
    <>
      {c.onlineMode ? <WorkspaceLayout c={c} /> : <div style={{display:'grid',placeItems:'center',minHeight:'100vh'}}>
        <Card title={'GMT 游戏管理 · '+c.p.id} style={{width:'min(400px,92vw)'}}>
          <Alert type="warning" title={c.error||'请从项目中心进入对应项目的 GMT'}/>
          <Button block href={import.meta.env.VITE_CENTER_URL||location.protocol+'//'+location.hostname+':5173/'}>前往项目中心</Button>
        </Card>
      </div>}
      {c.onlineMode && c.panel && <Panel c={c} />}
    </>
  )
})

export default App
