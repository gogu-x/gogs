package souljade

import (
	"github.com/gogu-x/gogs/def"
	"github.com/gogu-x/gogs/game/play/internal/logic/souljade/instance"
	"github.com/gogu-x/gogs/game/play/internal/logic/task"
	"github.com/gogu-x/gogs/game/play/internal/player"
	"github.com/gogu-x/gogs/game/play/internal/player/souljade"
	"github.com/gogu-x/gogs/glconf"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
)

// fillAffixes 只补新解锁的位置，已有的旧版第二格须由玩家主动改选。
func fillAffixes(item *souljade.Item, level *glconf.SoulJadeLevelCfg) bool {
	cfg := glconf.GetSoulJadeCfgNoErr(item.GetConfigID())
	if cfg.GetInnateEffectID() > 0 && len(item.GetAffixes()) == instance.BranchIndex && int(level.GetAffixCount()) > instance.BranchIndex {
		if item.GetLevel() < instance.BranchLevel || cfg.GetBranchA() == cfg.GetBranchB() ||
			!instance.IsBranch(cfg, cfg.GetBranchA()) || !instance.IsBranch(cfg, cfg.GetBranchB()) {
			return false
		}
		branch := &souljade.Affix{Attribute: cfg.GetBranchA()}
		// 旧版首格已洗出本玉分支时原样移入第二格，首格补回本玉主属性，避免重复或覆盖。
		if first := item.GetAffixes()[0]; instance.IsBranch(cfg, first.GetAttribute()) {
			branch = first
			item.ReplaceAffix(0, &souljade.Affix{Attribute: cfg.GetInitialAttribute(), Permille: level.GetNewAffixPermille()})
		}
		item.AddAffix(branch)
	}
	used := make(map[int32]bool)
	for _, affix := range item.GetAffixes() {
		used[affix.GetAttribute()] = true
	}
	for _, attribute := range level.GetAllowedAttributes() {
		if len(item.GetAffixes()) >= int(level.GetAffixCount()) {
			break
		}
		if !used[attribute] {
			item.AddAffix(&souljade.Affix{Attribute: attribute, Permille: level.GetNewAffixPermille()})
			used[attribute] = true
		}
	}
	return len(item.GetAffixes()) == int(level.GetAffixCount())
}

// Upgrade 把魂玉升到下一级并扣除公共资源中的玉髓。
// 升级后的词条数值超出配置上限时返回 CONFIG_UNAVAILABLE，此时数据保持不变。
func Upgrade(p *player.Player, instanceID string) pb_common.ErrCode {
	mgr := p.GetSoulJadeMgr()
	if mgr == nil {
		return pb_common.ErrCode_LOADOUT_UNAVAILABLE
	}
	item := mgr.Item(instanceID)
	if item == nil {
		return pb_common.ErrCode_ITEM_NOT_OWNED
	}
	if !validItem(item) || item.GetPendingAffix() != nil {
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

	// 先在副本上计算，结果合法后才写回，保证失败时数据不变
	updated := item.DeepCopy()
	updated.SetLevel(next.GetCfgID())
	for _, affix := range updated.GetAffixes() {
		if glconf.GetSoulJadeEffectAffixCfgNoErr(affix.GetAttribute()) != nil {
			continue
		}
		value := int64(affix.GetPermille()) + int64(next.GetUpgradePermille())
		if value > int64(next.GetRefineMaxPermille()) {
			return pb_common.ErrCode_CONFIG_UNAVAILABLE
		}
		affix.SetPermille(int32(value))
	}
	if !fillAffixes(updated, next) || !validItem(updated) {
		return pb_common.ErrCode_CONFIG_UNAVAILABLE
	}

	item.ApplyUpgrade(updated.GetLevel(), updated.GetAffixes())
	if assets != nil {
		assets.Del(essenceID, cost)
	}
	p.MarkDirty()
	task.Publish(p, task.Event{Goal: def.TaskUpgradeSoulJade, Count: 1})
	return pb_common.ErrCode_OK
}
