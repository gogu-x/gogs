package internal

import (
	"time"

	"github.com/gogu-x/gogs/cross/kit"
	"github.com/gogu-x/gogs/cross/room"
	"github.com/gogu-x/gogs/def"
	"github.com/gogu-x/tree"
)

// Options 定义多人秘境玩法管理 Actor 的启动依赖配置。
type Options struct {
	ServerID         int
	NodeID           int
	Notifier         kit.Notifier
	IdleTimeout      time.Duration
	SingleServerOnly bool
}

// Manager 是 Cross 进程顶层的多人秘境玩法管理 Actor，内部调用底层 cross/room 创建和回收单人/多人房间。
type Manager struct {
	router           tree.Router
	self             tree.PID
	rooms            *room.Registry
	singleServerOnly bool
}

// NewManager 创建多人秘境玩法管理 Actor 实例。
func NewManager(opts Options) *Manager {
	return &Manager{
		rooms: room.NewRegistry(
			def.PlayKeyMultiRealm,
			opts.ServerID,
			opts.NodeID,
			opts.Notifier,
			opts.IdleTimeout,
		),
		singleServerOnly: opts.SingleServerOnly,
	}
}

// Name 返回多人秘境玩法管理 Actor 的跨进程寻址注册名。
func (m *Manager) Name() string {
	return def.CrossMultiRealm
}

// MailboxSize 返回多人秘境玩法管理 Actor 的邮箱容量。
func (m *Manager) MailboxSize() int {
	return 1024
}

// OnInit 初始化多人秘境管理器的消息路由。
func (m *Manager) OnInit(ctx tree.Context) {
	m.self = ctx.Self()
	m.initRouter()
}

// OnStop 响应多人秘境管理器停止回调。
func (m *Manager) OnStop(_ tree.Context) {}

// HandleMessage 将收到的邮箱消息交给已注册的类型路由处理。
func (m *Manager) HandleMessage(ctx tree.Context, msg interface{}) {
	m.router.Route(ctx, msg)
}
