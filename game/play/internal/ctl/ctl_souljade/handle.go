package ctl_souljade

import (
	"github.com/gogu-x/gogs/def"
	"github.com/gogu-x/gogs/game/play/internal/core"
	"github.com/gogu-x/gogs/game/play/internal/ctl/ctl_assets"
	"github.com/gogu-x/gogs/game/play/internal/player/souljade"
	"github.com/gogu-x/gogs/game/play/internal/player/task"
	"github.com/gogu-x/gogs/glconf"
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

	if ack.Code = checkChange(p.GetSoulJadeMgr(), slot, instanceID); ack.Code != pb_common.ErrCode_OK {
		tlog.Log.Error("[ctl_souljade/OnChangeSoulJade] 更换校验失败, pid=%v slot=%v instance=%v code=%v", uid, slot, instanceID, ack.Code)
		ctx.CastPlayerMsg(uid, ack)
		return
	}
	souljade.Change(p, slot, instanceID)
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

	if ack.Code = checkUpgrade(p, instanceID); ack.Code != pb_common.ErrCode_OK {
		tlog.Log.Error("[ctl_souljade/OnUpgradeSoulJade] 升级校验失败, pid=%v instance=%v code=%v", uid, instanceID, ack.Code)
		ctx.CastPlayerMsg(uid, ack)
		return
	}
	if ack.Code = souljade.Upgrade(p, instanceID); ack.Code != pb_common.ErrCode_OK {
		tlog.Log.Error("[ctl_souljade/OnUpgradeSoulJade] 升级执行失败, pid=%v instance=%v code=%v", uid, instanceID, ack.Code)
		ctx.CastPlayerMsg(uid, ack)
		return
	}
	task.Publish(p, task.Event{Goal: def.TaskUpgradeSoulJade, Count: 1})
	ack.Data = souljade.BuildData(p)
	ctx.CastPlayerMsg(uid, ack)
	ctl_assets.PushChanges(ctx)
	tlog.Log.Info("[ctl_souljade/OnUpgradeSoulJade] 魂玉升级成功, pid=%v instance=%v", uid, instanceID)
}

// OnRefineSoulJade 校验并洗练指定魂玉的词条，成功时返回最新魂玉数据，失败时只返回错误码。
func OnRefineSoulJade(ctx *core.Context, req *pb_souljade.RefineRoleSoulJadeReq) {
	uid := ctx.PlayerID()
	p := ctx.GetPlayer()
	target, material, attribute := req.GetTargetInstanceId(), req.GetMaterialInstanceId(), req.GetAttribute()
	ack := &pb_souljade.RefineRoleSoulJadeAck{RequestId: req.GetRequestId()}

	if ack.Code = checkRefine(p.GetSoulJadeMgr(), target, material, attribute); ack.Code != pb_common.ErrCode_OK {
		tlog.Log.Error("[ctl_souljade/OnRefineSoulJade] 洗练校验失败, pid=%v target=%v material=%v attribute=%v code=%v", uid, target, material, attribute, ack.Code)
		ctx.CastPlayerMsg(uid, ack)
		return
	}
	if ack.Code = souljade.Refine(p, target, material, attribute); ack.Code != pb_common.ErrCode_OK {
		tlog.Log.Error("[ctl_souljade/OnRefineSoulJade] 洗练执行失败, pid=%v target=%v material=%v attribute=%v code=%v", uid, target, material, attribute, ack.Code)
		ctx.CastPlayerMsg(uid, ack)
		return
	}
	task.Publish(p, task.Event{Goal: def.TaskRefineSoulJade, Count: 1})
	ack.Data = souljade.BuildData(p)
	ctx.CastPlayerMsg(uid, ack)
	tlog.Log.Info("[ctl_souljade/OnRefineSoulJade] 魂玉洗练成功, pid=%v target=%v material=%v attribute=%v", uid, target, material, attribute)
}

// checkChange 校验更换魂玉的槽位、实例归属、实例状态和同类魂玉不重复装备。
func checkChange(mgr *souljade.Mgr, slot int32, instanceID string) pb_common.ErrCode {
	if mgr == nil {
		return pb_common.ErrCode_LOADOUT_UNAVAILABLE
	}
	config := glconf.GetSoulJadeInit()
	if config == nil {
		return pb_common.ErrCode_CONFIG_UNAVAILABLE
	}
	if slot < 1 || slot > config.GetSoulJadeSlotCount() {
		return pb_common.ErrCode_INVALID_SLOT
	}
	// 实例编号为空表示卸下槽位，不需要校验实例
	if instanceID == "" {
		return pb_common.ErrCode_OK
	}
	item := mgr.GetItems()[instanceID]
	if item == nil {
		return pb_common.ErrCode_ITEM_NOT_OWNED
	}
	if !souljade.ValidItem(item) {
		return pb_common.ErrCode_INVALID_ITEM_STATE
	}
	if souljade.HasSameConfigEquipped(mgr, slot, item.GetConfigID()) {
		return pb_common.ErrCode_DUPLICATE_JADE
	}
	return pb_common.ErrCode_OK
}

// checkUpgrade 校验魂玉升级的实例归属、实例状态、等级上限和玉髓数量。
func checkUpgrade(p souljade.Player, instanceID string) pb_common.ErrCode {
	mgr := p.GetSoulJadeMgr()
	if mgr == nil {
		return pb_common.ErrCode_LOADOUT_UNAVAILABLE
	}
	item := mgr.GetItems()[instanceID]
	if item == nil {
		return pb_common.ErrCode_ITEM_NOT_OWNED
	}
	if !souljade.ValidItem(item) {
		return pb_common.ErrCode_INVALID_ITEM_STATE
	}
	next := glconf.GetNextSoulJadeLevel(item.GetLevel())
	if next == nil {
		return pb_common.ErrCode_MAX_LEVEL_REACHED
	}
	if glconf.GetValidSoulJadeLevel(next.GetCfgID()) != next {
		return pb_common.ErrCode_CONFIG_UNAVAILABLE
	}
	essenceID := souljade.EssenceItemID()
	if essenceID == 0 {
		return pb_common.ErrCode_CONFIG_UNAVAILABLE
	}
	if p.GetAssetMgr().Get(essenceID) < souljade.UpgradeCost(item) {
		return pb_common.ErrCode_INSUFFICIENT_ESSENCE
	}
	return pb_common.ErrCode_OK
}

// checkRefine 校验洗练的目标和材料归属、实例状态、材料未装备、目标词条存在和洗练池非空。
func checkRefine(mgr *souljade.Mgr, target, material string, attribute int32) pb_common.ErrCode {
	if mgr == nil {
		return pb_common.ErrCode_LOADOUT_UNAVAILABLE
	}
	items := mgr.GetItems()
	item, materialItem := items[target], items[material]
	if item == nil || materialItem == nil {
		return pb_common.ErrCode_ITEM_NOT_OWNED
	}
	if target == material || !souljade.ValidItem(item) || !souljade.ValidItem(materialItem) {
		return pb_common.ErrCode_INVALID_ITEM_STATE
	}
	if souljade.IsEquipped(mgr, material) {
		return pb_common.ErrCode_INVALID_ITEM_STATE
	}
	if souljade.AffixIndex(item, attribute) < 0 {
		return pb_common.ErrCode_INVALID_ITEM_STATE
	}
	if len(souljade.RefinePool(item, attribute)) == 0 {
		return pb_common.ErrCode_CONFIG_UNAVAILABLE
	}
	return pb_common.ErrCode_OK
}
