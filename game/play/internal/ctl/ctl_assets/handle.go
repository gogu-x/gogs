package ctl_assets

import (
	"github.com/gogu-x/gogs/game/play/internal/core"
	"github.com/gogu-x/gogs/game/play/internal/logic/assets"
	"github.com/gogu-x/gogs/ipb"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
	"github.com/gogu-x/tree/tlog"
)

// Register 注册公共资源模块的全部消息。
func Register(actor *core.PlayerActor) {
	core.RegisterSysMsg(actor, (*ipb.ActvAssetTrade)(nil), OnActvAssetTrade)
}

// PushChanges 把本次请求中发生变化的资源余额推送给当前玩家，没有变化时不推送。
// 修改公共资源的业务处理完成后调用。
func PushChanges(ctx *core.Context) {
	ntf := ctx.GetPlayer().GetAssetMgr().PackChanges()
	if ntf == nil {
		return
	}
	if !ctx.CastPlayerMsg(ctx.PlayerID(), ntf) {
		tlog.Log.Error("[ctl_assets/PushChanges] 资源变化推送失败, pid=%v count=%v", ctx.PlayerID(), len(ntf.GetAssets()))
	}
}

// PushAll 把玩家全部资源余额推送给当前玩家，登录成功后调用。
func PushAll(ctx *core.Context) {
	ntf := ctx.GetPlayer().GetAssetMgr().PackAll()
	if !ctx.CastPlayerMsg(ctx.PlayerID(), ntf) {
		tlog.Log.Error("[ctl_assets/PushAll] 全量资源推送失败, pid=%v count=%v", ctx.PlayerID(), len(ntf.GetAssets()))
	}
}

// OnActvAssetTrade 处理活动发起的资源交易，成功后推送资源变化。
func OnActvAssetTrade(ctx *core.Context, tx *ipb.ActvAssetTrade) {
	if tx == nil {
		return
	}
	code := pb_common.ErrCode_ACTV_UNAVAILABLE
	uid := ctx.PlayerID()
	if current := ctx.GetPlayer(); current != nil && tx.GetUID() == uid {
		code = assets.ApplyAssetTrade(current, tx)
		if code == pb_common.ErrCode_OK {
			PushChanges(ctx)
		}
	}
	ctx.Response(code, nil)

	tlog.Log.Info("[ctl_assets/OnActvAssetTrade] 资源处理完成, pid=%v actv=%v sequence=%v code=%v", uid, tx.GetActvID(), tx.GetSequence(), code)
}
