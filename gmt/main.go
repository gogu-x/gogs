// Package main 每个项目运行一个独立 GMT 实例。
package main

import (
	"context"
	"os"
	"strings"

	"github.com/gogu-x/gogs/conf"
	"github.com/gogu-x/gogs/gmt/internal"
	"github.com/gogu-x/gogs/natsrpc"
	_ "github.com/gogu-x/gogs/pb"
	"github.com/gogu-x/tree"
	"github.com/gogu-x/tree/db/mongorpc"
	"github.com/gogu-x/tree/tlog"
	"github.com/urfave/cli/v3"
)

// main 通过统一的命令行配置、日志和 Actor 生命周期启动 GMT。
func main() {
	defer tlog.Shutdown(tlog.DefaultFlushTimeout)
	cmd := &cli.Command{
		Name:  "gmt",
		Usage: "game management service",
		Flags: conf.ConnectionFlags(),
		Action: func(ctx context.Context, c *cli.Command) error {
			if err := conf.LoadAndApply(c); err != nil {
				return err
			}
			tlog.NewLog(conf.LogPath, 0)
			cfg := conf.GMT
			if err := cfg.Validate(); err != nil {
				return err
			}

			db := mongorpc.Connect(
				conf.MongoURL, conf.MongoUsername, conf.MongoPassword, "gmt_"+strings.ToLower(cfg.Project),
			)
			defer db.Client().Disconnect(context.Background())
			actor, err := internal.New(ctx, cfg, db)
			if err != nil {
				return err
			}

			tree.Spawn(
				natsrpc.NewNats(natsrpc.GMTModule(cfg.Project), 0, 0, conf.NatsURL),
				actor,
			)
			tlog.Info("[gmt/main] 管理服务启动, project=%s addr=%s", cfg.Project, cfg.Addr)
			tree.Start()
			return nil
		},
	}
	if err := cmd.Run(context.Background(), os.Args); err != nil {
		tlog.Fatal("[gmt/main] 服务退出, err=%v", err)
	}
}
