package souljade

import "sort"

// CountByConfigID 统计玩家拥有的同配置魂玉数量，包含已镶嵌的魂玉。
func (mgr *Mgr) CountByConfigID(configID int32) int64 {
	if mgr == nil || configID <= 0 {
		return 0
	}
	var count int64
	for _, item := range mgr.GetItems() {
		if item.GetConfigID() == configID {
			count++
		}
	}
	return count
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

// SlotItemID 返回槽位中记录的实例编号，空槽位返回空字符串。
func (mgr *Mgr) SlotItemID(slot int32) string { return mgr.GetSlots()[slot] }

// SortedItemIDs 按实例编号升序返回存档中的键。
func (mgr *Mgr) SortedItemIDs() []string {
	items := mgr.GetItems()
	keys := make([]string, 0, len(items))
	for key := range items {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
