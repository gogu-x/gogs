package souljade

import (
	"slices"

	"github.com/gogu-x/gogs/game/play/internal/logic/souljade/instance"
	"github.com/gogu-x/gogs/game/play/internal/player/souljade"
	"github.com/gogu-x/gogs/glconf"
)

// validItem 沿用发放与养成共用的魂玉实例校验规则。
func validItem(item *souljade.Item) bool {
	return instance.ValidItem(item)
}

// refinePool 返回洗练指定词条时可抽取的候选项，已排除魂玉上其他词条的属性。
func refinePool(item *souljade.Item, attribute int32) []glconf.SoulJadeRefineCandidate {
	retained := make(map[int32]bool)
	for _, affix := range item.GetAffixes() {
		if affix.GetAttribute() != attribute {
			retained[affix.GetAttribute()] = true
		}
	}
	return slices.DeleteFunc(slices.Clone(glconf.GetSoulJadeRefinePool(item.GetLevel())), func(c glconf.SoulJadeRefineCandidate) bool {
		return retained[c.GetID()]
	})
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
