package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/gogu-x/gogs/conf"
	"github.com/gogu-x/gogs/def"
	"github.com/gogu-x/gogs/game/actv"
	"github.com/gogu-x/gogs/game/battle"
	gamecmd "github.com/gogu-x/gogs/game/cmd"
	"github.com/gogu-x/gogs/game/cross"
	gameevent "github.com/gogu-x/gogs/game/event"
	"github.com/gogu-x/gogs/game/gate"
	"github.com/gogu-x/gogs/game/guild"
	"github.com/gogu-x/gogs/glconf"
	"github.com/gogu-x/gogs/natsrpc"
	_ "github.com/gogu-x/gogs/pb"
	"github.com/gogu-x/gogs/pprof/diagnostics"
	"github.com/gogu-x/gogs/rpc/platformrpc"
	"github.com/gogu-x/tree/cluster"
	"github.com/gogu-x/tree/db/mongorpc"
	"github.com/gogu-x/tree/tlog"

	"github.com/gogu-x/tree"
	"github.com/urfave/cli/v3"
)

func main() {
	defer tlog.Shutdown(tlog.DefaultFlushTimeout)
	cmd := &cli.Command{
		Name:  "game",
		Usage: "game server",
		Flags: conf.ConnectionFlags(),
		Action: func(ctx context.Context, c *cli.Command) error {
			if err := conf.LoadAndApply(c); err != nil {
				return err
			}
			tlog.NewLog(conf.LogPath, 0)
			tlog.Info(
				"[game/main] 加载游戏服配置, env=%s project=%s server=%d node=%d",
				conf.Env, conf.PlatformProjectID, conf.ServerID, conf.NodeId,
			)
			stopDiagnostics, err := diagnostics.Start(conf.GamePprofAddr(), c.Int("pprof-block-rate"), c.Int("pprof-mutex-fraction"))
			if err != nil {
				return err
			}
			defer stopDiagnostics()

			if err := cluster.Init(ctx, conf.EtcdEndpoints); err != nil {
				return err
			}
			defer cluster.Close()

			serverID := fmt.Sprintf("%d", conf.ServerID)
			if err := cluster.StartService(
				def.ServiceGame,
				serverID,
				fmt.Sprintf("%d", conf.NodeId),
				conf.GameAddr(),
			); err != nil {
				return err
			}

			db := mongorpc.Connect(
				conf.MongoURL,
				conf.MongoUsername,
				conf.MongoPassword,
				fmt.Sprintf("game_%v", serverID),
			)

			if err := glconf.LoadAllConfs(conf.GconfDbUri, conf.GconfDb, true); err != nil {
				tlog.Log.Error("load confs error: %v", err)
				return err
			}
			tree.Spawn(
				mongorpc.NewActor(def.Mongo, db, mongorpc.WithWorkers(16)),
				natsrpc.NewNats(natsrpc.Game, conf.ServerID, conf.NodeId, conf.NatsURL),
				platformrpc.NewActor(),
				battle.New(nil, nil, conf.ServerID, conf.NodeId),
				cross.New(nil, nil, conf.ServerID, conf.NodeId),
				guild.NewGuild(),
				actv.NewActv(),
				gate.NewGate(),
				gamecmd.New(),
			)
			gameevent.SendToActors(gameevent.NewServerOpened(), []string{def.Guild, def.ActorActv, def.BattleClient, def.CrossClient, def.GameGate})

			quit := make(chan os.Signal, 1)
			signal.Notify(quit, os.Interrupt, syscall.SIGTERM)
			<-quit
			signal.Stop(quit)

			if err := gameevent.SendToActors(
				gameevent.NewServerClosing(),
				[]string{def.GameGate, def.BattleClient, def.CrossClient, def.Guild, def.ActorActv},
			); err != nil {
				tlog.Log.Error("[game/main] 关服事件处理失败, err=%v", err)
			}
			tree.Shutdown()
			return nil
		},
	}

	if err := cmd.Run(context.Background(), os.Args); err != nil {
		tlog.Log.Error("%s", err)
	}
}
