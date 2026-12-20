package souljade

import (
	"github.com/gogu-x/gogs/game/play/internal/logic/souljade/instance"
	"github.com/gogu-x/gogs/game/play/internal/player/souljade"
	"github.com/gogu-x/gogs/glconf"
)

// validItem 沿用发放与养成共用的魂玉实例校验规则。
func validItem(item *souljade.Item) bool {
	return instance.ValidItem(item)
}

// refineSlotCount 返回当前可重置的已有位置数，加上未达本级上限时可追加的一个位置。
func refineSlotCount(item *souljade.Item) int {
	limit := glconf.GetValidSoulJadeLevel(item.GetLevel()).GetAffixCount()
	return min(len(item.GetAffixes())+1, int(limit))
}

// refinePool 收集该位置全部合法候选，剔除当前魂玉其他位置已拥有的词条。
func refinePool(item *souljade.Item, index int) []glconf.SoulJadeRefineCandidate {
	if index < 0 || index >= refineSlotCount(item) {
		return nil
	}
	retained := make(map[int32]bool)
	for i, affix := range item.GetAffixes() {
		if i != index {
			retained[affix.GetAttribute()] = true
		}
	}
	var candidates []glconf.SoulJadeRefineCandidate
	for _, candidate := range glconf.GetSoulJadeRefinePool(item.GetLevel()) {
		if retained[candidate.GetID()] {
			continue
		}
		candidates = append(candidates, candidate)
	}
	return candidates
}

// equippedItems 返回按槽位排列的有效魂玉，同一配置只保留首个实例。
func equippedItems(mgr *souljade.Mgr) []*souljade.Item {
	config := glconf.GetSoulJadeInit()
	if mgr == nil || config == nil {
		return nil
	}
	var equipped []*souljade.Item
	seen := make(map[int32]bool)
	for slot := int32(1); slot <= config.GetSoulJadeSlotCount(); slot++ {
		item := mgr.Item(mgr.SlotItemID(slot))
		if !validItem(item) || seen[item.GetConfigID()] {
			continue
		}
		seen[item.GetConfigID()] = true
		equipped = append(equipped, item)
	}
	return equipped
}
