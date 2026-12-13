// Package ctl_gm 分发经项目签名验证的玩家指令。
package ctl_gm

import (
	"strings"

	"github.com/gogu-x/gogs/game/play/internal/core"
	"github.com/gogu-x/gogs/game/play/internal/player"
	"github.com/gogu-x/gogs/pb/sspb"
)

type successHandler func(*core.Context, *sspb.GMExecuteAck)

type commandRoute struct {
	handle       func(*player.Player, string, []string) *sspb.GMExecuteAck // 指令处理函数。
	afterSuccess successHandler                                            // 可选的成功处理，如推送和存盘。
}

// commandRoutes 按指令名注册，所有玩家共用这张只读路由表。
var commandRoutes = map[string]commandRoute{
	"player.info":  {handle: playerInfo},
	"asset.adjust": {handle: adjustAsset, afterSuccess: afterAdjustAsset},
}

// Register 注册玩家管理入口。
func Register(actor *core.PlayerActor) {
	core.RegisterSysMsg(actor, (*sspb.GMCommand)(nil), OnCommand)
}

// OnCommand 查询直接返回，修改随玩家存盘后确认。
func OnCommand(ctx *core.Context, cmd *sspb.GMCommand) {
	reply, afterSuccess := execute(ctx.GetPlayer(), cmd)
	if afterSuccess == nil {
		ctx.Response(reply, nil)
		return
	}
	afterSuccess(ctx, reply)
}

// execute 校验请求归属，按指令名路由并将剩余参数交给处理函数。
func execute(p *player.Player, cmd *sspb.GMCommand) (*sspb.GMExecuteAck, successHandler) {
	fields := strings.Fields(cmd.GetLine())
	if p == nil || cmd.GetTask() == "" || cmd.GetUID() != p.GetUID() || len(fields) == 0 {
		return &sspb.GMExecuteAck{Code: "invalid"}, nil
	}
	route, ok := commandRoutes[fields[0]]
	if !ok {
		return &sspb.GMExecuteAck{Code: "unsupported_command"}, nil
	}
	reply := route.handle(p, cmd.GetTask(), fields[1:])
	if reply.GetCode() != "ok" {
		return reply, nil
	}
	return reply, route.afterSuccess
}
