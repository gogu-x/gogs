package ctl_realm

import (
	"github.com/gogu-x/gogs/game/play/internal/core"
	"github.com/gogu-x/gogs/game/play/internal/ctl/ctl_assets"
	"github.com/gogu-x/gogs/game/play/internal/logic/realm"
	"github.com/gogu-x/gogs/pb/cspb/pb_battle"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
)

// Register 注册秘境地图查询和宝箱领取请求。
func Register(actor *core.PlayerActor) {
	core.RegisterPlayerMsg(actor, (*pb_battle.GetRealmMapReq)(nil), OnGetRealmMap)
	core.RegisterPlayerMsg(actor, (*pb_battle.ClaimRealmChestReq)(nil), OnClaimRealmChest)
}

// OnGetRealmMap 返回世界地图的入口进度或指定秘境已经揭开的区域。
func OnGetRealmMap(ctx *core.Context, req *pb_battle.GetRealmMapReq) {
	if req.GetOverview() {
		ctx.CastPlayerMsg(ctx.PlayerID(), realm.Overview(ctx.GetPlayer()))
		return
	}
	ctx.CastPlayerMsg(ctx.PlayerID(), realm.Map(ctx.GetPlayer(), req.GetRealmId()))
}

// OnClaimRealmChest 领取可见秘藏，成功后同时同步资产余额和地图。
func OnClaimRealmChest(ctx *core.Context, req *pb_battle.ClaimRealmChestReq) {
	ack := realm.ClaimChest(ctx.GetPlayer(), req.GetRealmId(), req.GetPointId())
	if ack.Code == pb_common.ErrCode_OK {
		ctl_assets.PushChanges(ctx)
	}
	ctx.CastPlayerMsg(ctx.PlayerID(), ack)
}
