// Package cmd 负责游戏服管理指令的接收和分发。
package cmd

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/gogu-x/gogs/conf"
	"github.com/gogu-x/gogs/def"
	"github.com/gogu-x/gogs/natsrpc"
	"github.com/gogu-x/tree"
	"github.com/gogu-x/tree/tlog"
)

// GMActor 通过现有 NATS Actor 接收管理请求。
type GMActor struct {
	identity natsrpc.GMIdentity      // 当前项目凭证。
	catalog  []byte                  // 心跳随签名上报的本机指令说明。
	router   tree.Router             // 本地消息分发。
	cancel   context.CancelFunc      // 关闭心跳。
	writes   map[string]*writeResult // 未过期的节点和区服写指令，仅在当前 Actor 内访问。
	reloads  chan reloadRequest      // 后台串行执行配置重载，避免阻塞心跳。
}

type heartbeat struct{}

// New 创建管理入口，初始化不依赖 GMT 在线。
func New() *GMActor { return &GMActor{} }

// Name 返回游戏服管理入口名称。
func (*GMActor) Name() string { return def.GMT }

// OnInit 注册消息，配置有效时启动周期心跳。
func (a *GMActor) OnInit(ctx tree.Context) {
	a.identity = natsrpc.GMIdentity{Project: strings.ToUpper(strings.TrimSpace(conf.PlatformProjectID)), Secret: conf.GMT.Secret}
	if len(a.identity.Secret) < 32 || a.identity.Project == "" {
		tlog.Info("[cmd/OnInit] 管理配置缺失或无效，未启用远程管理")
		return
	}
	catalog, err := json.Marshal(Commands())
	if err != nil {
		tlog.Error("[cmd/OnInit] 管理指令说明编码失败，未启用远程管理, err=%v", err)
		return
	}
	a.catalog = catalog
	a.register()
	run, cancel := context.WithCancel(context.Background())
	a.cancel = cancel
	a.writes = make(map[string]*writeResult)
	a.reloads = make(chan reloadRequest, 16)
	go runReloads(run, ctx.Self(), a.reloads, reloadTable)
	go sendHeartbeats(run, ctx.Self())
}

// sendHeartbeats 仅投递本地消息，网络请求由 Actor 异步发起。
func sendHeartbeats(ctx context.Context, pid tree.PID) {
	tick := time.NewTicker(3 * time.Second)
	defer tick.Stop()
	for {
		if !tree.Send(pid, &heartbeat{}) {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// OnStop 停止心跳和待执行的配置重载，不触碰进程共享连接。
func (a *GMActor) OnStop(tree.Context) {
	if a.cancel != nil {
		a.cancel()
	}
}
