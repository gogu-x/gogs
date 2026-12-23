package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/gogu-x/gogs/conf"
	"github.com/gogu-x/gogs/cross/multirealm"
	"github.com/gogu-x/gogs/def"
	gameevent "github.com/gogu-x/gogs/game/event"
	"github.com/gogu-x/gogs/glconf"
	"github.com/gogu-x/gogs/natsrpc"
	_ "github.com/gogu-x/gogs/pb"
	"github.com/gogu-x/gogs/pprof/diagnostics"
	"github.com/gogu-x/tree"
	"github.com/gogu-x/tree/cluster"
	"github.com/gogu-x/tree/db/mongorpc"
	"github.com/gogu-x/tree/tlog"
	"github.com/urfave/cli/v3"
)

// main 启动跨服服务进程，挂载各具体跨服玩法管理 Actor（底层共用 cross/room）并支持优雅停服摘流。
func main() {
	defer tlog.Shutdown(tlog.DefaultFlushTimeout)
	cmd := &cli.Command{
		Name:  "cross",
		Usage: "multi-gameplay cross service",
		Flags: conf.ConnectionFlags(),
		Action: func(ctx context.Context, c *cli.Command) error {
			if err := conf.LoadAndApply(c); err != nil {
				return err
			}
			tlog.NewLog(conf.LogPath, 0)

			stopDiagnostics, err := diagnostics.Start(conf.CrossPprofAddr(), c.Int("pprof-block-rate"), c.Int("pprof-mutex-fraction"))
			if err != nil {
				return err
			}
			defer stopDiagnostics()

			if err := cluster.Init(ctx, conf.EtcdEndpoints); err != nil {
				return err
			}
			defer cluster.Close()

			if err := cluster.StartService(
				def.ServiceCross,
				fmt.Sprint(conf.ServerID),
				fmt.Sprint(conf.NodeId),
				conf.CrossAddr(),
			); err != nil {
				return err
			}

			db := mongorpc.Connect(conf.MongoURL, conf.MongoUsername, conf.MongoPassword, "cross")

			if err := glconf.LoadAllConfs(conf.GconfDbUri, conf.GconfDb, true); err != nil {
				tlog.Log.Error("load confs error: %v", err)
				return err
			}
			if len(glconf.GetAllRealmMapCfg()) == 0 || len(glconf.GetAllRealmPointCfg()) == 0 {
				err := fmt.Errorf("cross: 配置库 %s (%s) 中 RealmMapCfg/RealmPointCfg 为空，请确认 --gconf-db 参数与 game/battle 一致（如 gs_conf_g1_dev）", conf.GconfDb, conf.GconfDbUri)
				tlog.Log.Error("[cross/main] %v", err)
				return err
			}

			// 顶层按具体玩法命名并挂载管理 Actor，底层房间能力由各玩法内部通过 cross/room 复用。
			gameplayActors := []string{
				def.CrossMultiRealm,
			}
			tree.Spawn(
				mongorpc.NewActor(def.Mongo, db, mongorpc.WithWorkers(16)),
				natsrpc.NewNats(natsrpc.Cross, conf.ServerID, conf.NodeId, conf.NatsURL),
				multirealm.New(conf.ServerID, conf.NodeId, nil),
			)
			gameevent.SendToActors(gameevent.NewServerOpened(), gameplayActors)
			tlog.Log.Info("[cross/main] 跨服服务启动, server=%v node=%v addr=%v", conf.ServerID, conf.NodeId, conf.CrossAddr())

			quit := make(chan os.Signal, 1)
			signal.Notify(quit, os.Interrupt, syscall.SIGTERM)
			<-quit
			signal.Stop(quit)

			// 先从服务发现撤销本节点避免新流量继续选点，再通知各玩法管理器摘流等待存量短局房间收尾。
			cluster.Close()
			if err := gameevent.SendToActors(gameevent.NewServerClosing(), gameplayActors); err != nil {
				tlog.Log.Error("[cross/main] 跨服服务摘流关服事件处理异常, err=%v", err)
			}
			tree.Shutdown()
			return nil
		},
	}
	if err := cmd.Run(context.Background(), os.Args); err != nil {
		tlog.Log.Error("%s", err)
	}
}
