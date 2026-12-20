package souljade

import (
	"github.com/gogu-x/gogs/def"
	"github.com/gogu-x/gogs/game/play/internal/logic/task"
	"github.com/gogu-x/gogs/game/play/internal/player"
	"github.com/gogu-x/gogs/glconf"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
)

// Upgrade 扣除玉髓并提高魂玉自身效果等级，数值词条仅通过洗练改变。
func Upgrade(p *player.Player, instanceID string) pb_common.ErrCode {
	mgr := p.GetSoulJadeMgr()
	if mgr == nil {
		return pb_common.ErrCode_LOADOUT_UNAVAILABLE
	}
	item := mgr.Item(instanceID)
	if item == nil {
		return pb_common.ErrCode_ITEM_NOT_OWNED
	}
	if !validItem(item) {
		return pb_common.ErrCode_INVALID_ITEM_STATE
	}
	next := glconf.GetNextSoulJadeLevel(item.GetLevel())
	if next == nil {
		return pb_common.ErrCode_MAX_LEVEL_REACHED
	}
	if glconf.GetValidSoulJadeLevel(next.GetCfgID()) != next {
		return pb_common.ErrCode_CONFIG_UNAVAILABLE
	}
	essenceID := uint64(glconf.GetSoulJadeInit().GetEssenceItemID())
	if essenceID == 0 {
		return pb_common.ErrCode_CONFIG_UNAVAILABLE
	}
	cost := glconf.GetValidSoulJadeLevel(item.GetLevel()).GetUpgradeCost()
	assets := p.GetAssetMgr()
	if assets.Get(essenceID) < cost {
		return pb_common.ErrCode_INSUFFICIENT_ESSENCE
	}

	// 只替换副本上的等级，校验新等级能否原样容纳所有现有词条。
	updated := *item
	updated.SetLevel(next.GetCfgID())
	if !validItem(&updated) {
		return pb_common.ErrCode_CONFIG_UNAVAILABLE
	}

	item.SetLevel(next.GetCfgID())
	if assets != nil {
		assets.Del(essenceID, cost)
	}
	p.MarkDirty()
	task.Publish(p, task.Event{Goal: def.TaskUpgradeSoulJade, Count: 1})
	return pb_common.ErrCode_OK
}
