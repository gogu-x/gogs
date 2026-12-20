package ctl_souljade

import (
	"github.com/gogu-x/gogs/game/play/internal/core"
	"github.com/gogu-x/gogs/game/play/internal/ctl/ctl_assets"
	"github.com/gogu-x/gogs/game/play/internal/logic/souljade"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
	"github.com/gogu-x/gogs/pb/cspb/pb_souljade"
	"github.com/gogu-x/tree/tlog"
)

// Register 注册魂玉模块的全部客户端消息。
func Register(actor *core.PlayerActor) {
	core.RegisterPlayerMsg(actor, (*pb_souljade.GetRoleSoulJadeReq)(nil), OnGetSoulJade)
	core.RegisterPlayerMsg(actor, (*pb_souljade.ChangeRoleSoulJadeReq)(nil), OnChangeSoulJade)
	core.RegisterPlayerMsg(actor, (*pb_souljade.UpgradeRoleSoulJadeReq)(nil), OnUpgradeSoulJade)
	core.RegisterPlayerMsg(actor, (*pb_souljade.RefineRoleSoulJadeReq)(nil), OnRefineSoulJade)
}

// OnGetSoulJade 返回玩家当前魂玉数据，玩家没有魂玉数据时 Data 为空。
func OnGetSoulJade(ctx *core.Context, req *pb_souljade.GetRoleSoulJadeReq) {
	uid := ctx.PlayerID()
	ack := &pb_souljade.GetRoleSoulJadeAck{RequestId: req.GetRequestId(), Code: pb_common.ErrCode_OK, Data: souljade.BuildData(ctx.GetPlayer())}
	ctx.CastPlayerMsg(uid, ack)
}

// OnChangeSoulJade 校验并更换或卸下指定槽位的魂玉，成功时返回最新魂玉数据，失败时只返回错误码。
func OnChangeSoulJade(ctx *core.Context, req *pb_souljade.ChangeRoleSoulJadeReq) {
	uid := ctx.PlayerID()
	p := ctx.GetPlayer()
	slot, instanceID := req.GetSlot(), req.GetInstanceId()
	ack := &pb_souljade.ChangeRoleSoulJadeAck{RequestId: req.GetRequestId()}

	if ack.Code = souljade.Change(p, slot, instanceID); ack.Code != pb_common.ErrCode_OK {
		tlog.Log.Error("[ctl_souljade/OnChangeSoulJade] 更换校验失败, pid=%v slot=%v instance=%v code=%v", uid, slot, instanceID, ack.Code)
		ctx.CastPlayerMsg(uid, ack)
		return
	}
	ack.Data = souljade.BuildData(p)
	ctx.CastPlayerMsg(uid, ack)
	tlog.Log.Info("[ctl_souljade/OnChangeSoulJade] 魂玉更换成功, pid=%v slot=%v instance=%v", uid, slot, instanceID)
}

// OnUpgradeSoulJade 校验并升级指定魂玉，成功时返回最新魂玉数据并推送玉髓变化，失败时只返回错误码。
func OnUpgradeSoulJade(ctx *core.Context, req *pb_souljade.UpgradeRoleSoulJadeReq) {
	uid := ctx.PlayerID()
	p := ctx.GetPlayer()
	instanceID := req.GetInstanceId()
	ack := &pb_souljade.UpgradeRoleSoulJadeAck{RequestId: req.GetRequestId()}

	if ack.Code = souljade.Upgrade(p, instanceID); ack.Code != pb_common.ErrCode_OK {
		tlog.Log.Error("[ctl_souljade/OnUpgradeSoulJade] 升级失败, pid=%v instance=%v code=%v", uid, instanceID, ack.Code)
		ctx.CastPlayerMsg(uid, ack)
		return
	}
	ack.Data = souljade.BuildData(p)
	ctx.CastPlayerMsg(uid, ack)
	ctl_assets.PushChanges(ctx)
	tlog.Log.Info("[ctl_souljade/OnUpgradeSoulJade] 魂玉升级成功, pid=%v instance=%v", uid, instanceID)
}

// OnRefineSoulJade 处理分支切换或词条洗练，成功时返回最新魂玉数据，失败时只返回错误码。
func OnRefineSoulJade(ctx *core.Context, req *pb_souljade.RefineRoleSoulJadeReq) {
	uid := ctx.PlayerID()
	p := ctx.GetPlayer()
	target, material, attribute := req.GetTargetInstanceId(), req.GetMaterialInstanceId(), req.GetAttribute()
	ack := &pb_souljade.RefineRoleSoulJadeAck{RequestId: req.GetRequestId()}

	opts := souljade.RefineOptions{BranchID: req.GetBranchId(), Pool: req.GetPool(), Action: req.GetRefineAction()}
	if ack.Code = souljade.RefineWithOptions(p, target, material, attribute, opts); ack.Code != pb_common.ErrCode_OK {
		tlog.Log.Error("[ctl_souljade/OnRefineSoulJade] 洗练失败, pid=%v target=%v material=%v attribute=%v action=%v code=%v", uid, target, material, attribute, opts.Action, ack.Code)
		ctx.CastPlayerMsg(uid, ack)
		return
	}
	ack.Data = souljade.BuildData(p)
	ctx.CastPlayerMsg(uid, ack)
	tlog.Log.Info("[ctl_souljade/OnRefineSoulJade] 魂玉洗练成功, pid=%v target=%v material=%v attribute=%v", uid, target, material, attribute)
}
