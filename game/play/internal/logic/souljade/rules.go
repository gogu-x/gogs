package souljade

import (
	"slices"

	"github.com/gogu-x/gogs/game/play/internal/player/souljade"
	"github.com/gogu-x/gogs/glconf"
)

// validItem 判断魂玉实例的定义、等级和词条是否符合当前配置。
func validItem(item *souljade.Item) bool {
	if item == nil || glconf.GetSoulJadeCfgNoErr(item.GetConfigID()) == nil {
		return false
	}
	level := glconf.GetValidSoulJadeLevel(item.GetLevel())
	if level == nil {
		return false
	}
	affixes := item.GetAffixes()
	if len(affixes) != int(level.GetAffixCount()) {
		return false
	}
	allowed := level.GetAllowedAttributes()
	seen := make(map[int32]bool)
	for _, affix := range affixes {
		attribute, value := affix.GetAttribute(), affix.GetPermille()
		if affix == nil || seen[attribute] {
			return false
		}
		if effect := glconf.GetSoulJadeEffectAffixCfgNoErr(attribute); effect != nil {
			if glconf.GetValidSoulJadeEffectAffix(attribute) == nil || value != 0 {
				return false
			}
		} else if !slices.Contains(allowed, attribute) || value <= 0 || value > level.GetRefineMaxPermille() {
			return false
		}
		seen[attribute] = true
	}
	return true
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

// itemBuffs 返回魂玉实例的属性词条，键为 BuffCfg.id，效果词条不计入。
func itemBuffs(item *souljade.Item) map[int32]int64 {
	buffs := make(map[int32]int64, len(item.GetAffixes()))
	for _, affix := range item.GetAffixes() {
		if glconf.GetSoulJadeEffectAffixCfgNoErr(affix.GetAttribute()) == nil {
			buffs[affix.GetAttribute()] += int64(affix.GetPermille())
		}
	}
	return buffs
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
