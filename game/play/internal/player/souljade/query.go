package souljade

import (
	"slices"

	"github.com/gogu-x/gogs/glconf"
)

// ValidItem 判断魂玉实例的定义、等级和词条是否符合当前配置。
func ValidItem(item *Item) bool {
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

// UpgradeCost 返回魂玉从当前等级升到下一级需要的玉髓数量，已满级或配置无效时返回 0。
func UpgradeCost(item *Item) int64 {
	level := glconf.GetValidSoulJadeLevel(item.GetLevel())
	if level == nil || glconf.GetNextSoulJadeLevel(item.GetLevel()) == nil {
		return 0
	}
	return level.GetUpgradeCost()
}

// EssenceItemID 返回魂玉升级消耗的玉髓资源编号，配置缺失时返回 0。
func EssenceItemID() uint64 {
	return uint64(glconf.GetSoulJadeInit().GetEssenceItemID())
}

// IsEquipped 判断魂玉实例是否装备在任一槽位上。
func IsEquipped(mgr *Mgr, instanceID string) bool {
	for _, id := range mgr.GetSlots() {
		if id == instanceID {
			return true
		}
	}
	return false
}

// HasSameConfigEquipped 判断除指定槽位外是否已装备同一定义的魂玉。
func HasSameConfigEquipped(mgr *Mgr, exceptSlot int32, configID int32) bool {
	items := mgr.GetItems()
	for slot, id := range mgr.GetSlots() {
		if slot == exceptSlot {
			continue
		}
		if equipped := items[id]; equipped != nil && equipped.GetConfigID() == configID {
			return true
		}
	}
	return false
}

// AffixIndex 返回魂玉上指定属性词条的下标，不存在时返回 -1。
func AffixIndex(item *Item, attribute int32) int {
	for i, affix := range item.GetAffixes() {
		if affix.GetAttribute() == attribute {
			return i
		}
	}
	return -1
}

// RefinePool 返回洗练指定词条时可抽取的候选项，已排除魂玉上其他词条的属性。
func RefinePool(item *Item, attribute int32) []glconf.SoulJadeRefineCandidate {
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

// ItemBuffs 返回魂玉实例的属性词条，键为 BuffCfg.id，效果词条不计入。
func ItemBuffs(item *Item) map[int32]int64 {
	buffs := make(map[int32]int64, len(item.GetAffixes()))
	for _, affix := range item.GetAffixes() {
		if glconf.GetSoulJadeEffectAffixCfgNoErr(affix.GetAttribute()) == nil {
			buffs[affix.GetAttribute()] += int64(affix.GetPermille())
		}
	}
	return buffs
}
