package souljade

import (
	"github.com/gogu-x/gogs/game/play/internal/logic/loadout"
	"github.com/gogu-x/gogs/game/play/internal/logic/souljade/instance"
	"github.com/gogu-x/gogs/game/play/internal/player"
	"github.com/gogu-x/gogs/game/play/internal/player/souljade"
	"github.com/gogu-x/gogs/glconf"
)

// excludedBranches 优先采用本玉第二格的选择，旧版任意位置的互斥分支按镶嵌顺序取首个，不改写存档。
func excludedBranches(items []*souljade.Item) map[int32]bool {
	excluded := make(map[int32]bool)
	choose := func(cfg *glconf.SoulJadeCfg, id int32) {
		if id == cfg.GetBranchA() {
			excluded[cfg.GetBranchB()] = true
		} else if id == cfg.GetBranchB() {
			excluded[cfg.GetBranchA()] = true
		}
	}
	var legacy []int32
	for _, item := range items {
		cfg := glconf.GetSoulJadeCfgNoErr(item.GetConfigID())
		for i, affix := range item.GetAffixes() {
			id := affix.GetAttribute()
			if glconf.GetValidSoulJadeEffectAffix(id).GetPool() != glconf.SoulJadePoolBranch {
				continue
			}
			if i != instance.BranchIndex || item.GetLevel() < instance.BranchLevel || !instance.IsBranch(cfg, id) {
				legacy = append(legacy, id)
			} else {
				choose(cfg, id)
			}
		}
	}
	// 仅旧档中分支可能出现在别的魂玉上，这时才需要查找未镶嵌的魂玉定义。
	if len(legacy) > 0 {
		for _, cfg := range glconf.GetAllSoulJadeCfg() {
			for _, id := range legacy {
				if !excluded[id] {
					choose(cfg, id)
				}
			}
		}
	}
	return excluded
}

// BattleBonuses 按槽位收集固定专属和养成词条，重复被动只保留首个，属性分别累加。
func BattleBonuses(p *player.Player) loadout.Bonuses {
	var result loadout.Bonuses
	items := equippedItems(p.GetSoulJadeMgr())
	if len(items) == 0 {
		return result
	}
	excluded := excludedBranches(items)
	seen := make(map[int32]bool)
	addPassive := func(id int32) {
		if id > 0 && !seen[id] {
			result.PassiveIDs = append(result.PassiveIDs, id)
			seen[id] = true
		}
	}
	for _, item := range items {
		addPassive(glconf.GetSoulJadeCfgNoErr(item.GetConfigID()).GetInnateEffectID())
		for _, affix := range item.GetAffixes() {
			if effect := glconf.GetValidSoulJadeEffectAffix(affix.GetAttribute()); effect != nil {
				if !excluded[affix.GetAttribute()] {
					addPassive(effect.GetPassiveID())
				}
			} else {
				result.AddBuff(affix.GetAttribute(), int64(affix.GetPermille()))
			}
		}
	}
	return result
}
