package internal

import (
	"context"
	"errors"
	"net"
	"net/http"
	"time"

	"github.com/gogu-x/gogs/conf"
	"github.com/gogu-x/gogs/def"
	"github.com/gogu-x/gogs/natsrpc"
	"github.com/gogu-x/gogs/rpc/platformrpc"
	"github.com/gogu-x/tree"
	"github.com/gogu-x/tree/tlog"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

// GMTActor 串行管理一个项目的区服、节点和任务。
type GMTActor struct {
	listener        net.Listener       // 启动前绑定端口，失败时由命令行返回错误。
	server          *http.Server       // 随管理服务关闭。
	handlers        tree.Router        // 业务消息路由。
	self            tree.PID           // 管理入口。
	run             context.Context    // 平台接口调用的生命周期。
	cancel          context.CancelFunc // 关停信号。
	platform        *platformrpc.PfRpc // 只使用项目级平台接口。
	syncing         map[int]bool       // 每个区服最多一个同步请求。
	busy            map[string]bool    // 每个节点最多一个待确认请求。
	project, center string
	store           *storage
	identity        natsrpc.GMIdentity // 项目身份。
	zones           map[int]zone
	nodes           map[string]node
	tasks           map[string]task
	logs            []entry
}

// New 加载本项目的区服和任务，准备 HTTP 监听。
func New(
	ctx context.Context,
	cfg conf.GMTConfig,
	db *mongo.Database,
) (*GMTActor, error) {
	s := &GMTActor{
		project: cfg.Project, center: conf.PlatformHTTPURL,
		store:    &storage{gmt: db},
		platform: platformrpc.NewGMTClient(cfg.Project),
		syncing:  map[int]bool{},
		identity: natsrpc.GMIdentity{Project: cfg.Project, Secret: cfg.Secret},
		zones:    map[int]zone{}, nodes: map[string]node{},
		tasks: map[string]task{},
	}
	if err := s.load(ctx); err != nil {
		return nil, err
	}
	listener, err := net.Listen("tcp", cfg.Addr)
	if err != nil {
		return nil, err
	}
	s.listener = listener
	return s, nil
}

// Name 返回管理服务的唯一业务入口。
func (*GMTActor) Name() string { return def.GMT }

// OnInit 启动定时调度，节点通信复用进程的 NATS 基础设施。
func (s *GMTActor) OnInit(ctx tree.Context) {
	s.self = ctx.Self()
	s.run, s.cancel = context.WithCancel(context.Background())
	s.busy = map[string]bool{}
	s.register()
	s.server = &http.Server{
		Handler:           s.router(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
	}
	go func() {
		if err := s.server.Serve(s.listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			tlog.Fatal("[gmt/OnInit] HTTP 服务退出, err=%v", err)
		}
	}()
	go schedule(s.run, s.self)
}

// schedule 周期任务只投递消息，业务数据始终归管理 Actor 所有。
func schedule(ctx context.Context, pid tree.PID) {
	tasks := time.NewTicker(4 * time.Second)
	zones := time.NewTicker(10 * time.Second)
	defer tasks.Stop()
	defer zones.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tasks.C:
			tree.Send(pid, &dispatch{})
		case <-zones.C:
			tree.Send(pid, &syncZones{})
		}
	}
}

// OnStop 停止调度和未完成的查询。
func (s *GMTActor) OnStop(tree.Context) {
	s.cancel()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := s.server.Shutdown(ctx); err != nil {
		tlog.Error("[gmt/OnStop] HTTP 服务关闭失败, err=%v", err)
	}
}

// HandleMessage 分发本地管理请求和区服上报。
func (s *GMTActor) HandleMessage(ctx tree.Context, msg any) { s.handlers.Route(ctx, msg) }
