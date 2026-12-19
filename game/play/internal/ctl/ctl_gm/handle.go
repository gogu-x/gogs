// Package ctl_gm 分发经项目签名验证的玩家指令。
package ctl_gm

import (
	"github.com/gogu-x/gogs/game/play/internal/core"
	"github.com/gogu-x/gogs/game/play/internal/ctl/ctl_assets"
	gmlogic "github.com/gogu-x/gogs/game/play/internal/logic/gm"
	"github.com/gogu-x/gogs/game/play/internal/player"
	"github.com/gogu-x/gogs/gmt/gm"
	"github.com/gogu-x/gogs/pb/sspb"
)

type successHandler func(*core.Context, *sspb.GMExecuteAck)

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

// execute 校验请求归属，将执行结果转换为回执及存盘后的回复方式。
func execute(p *player.Player, cmd *sspb.GMCommand) (*sspb.GMExecuteAck, successHandler) {
	if p == nil || cmd.GetUID() == 0 || cmd.GetUID() != p.GetUID() {
		return &sspb.GMExecuteAck{Code: "invalid"}, nil
	}
	result := gmlogic.Execute(p, gmlogic.Request{
		Task: cmd.GetTask(), ExecutionID: cmd.GetExecutionId(), ExpiresAt: cmd.GetExpiresAt(),
		Scope: gm.Scope(cmd.GetScope()), ReadOnly: cmd.GetReadOnly(), Line: cmd.GetLine(),
	})
	reply := &sspb.GMExecuteAck{Code: result.Code, Output: result.Output}
	if !result.WaitForSave {
		return reply, nil
	}
	if result.AssetsChanged {
		return reply, afterAdjustAsset
	}
	return reply, afterSave
}

// afterSave 等待写指令的回执与玩家数据一同存盘，重放时不再通知客户端。
func afterSave(ctx *core.Context, reply *sspb.GMExecuteAck) {
	ctx.ReplyAfterSave(reply)
}

// afterAdjustAsset 仅在实际修改了余额时推送资源变化。
func afterAdjustAsset(ctx *core.Context, reply *sspb.GMExecuteAck) {
	if ctx.SessionActive() {
		ctl_assets.PushChanges(ctx)
	}
	ctx.ReplyAfterSave(reply)
}
