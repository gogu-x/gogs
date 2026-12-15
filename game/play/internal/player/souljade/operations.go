package souljade

// Item 返回指定魂玉实例，存档中没有该实例时返回 nil。
func (mgr *Mgr) Item(id string) *Item { return mgr.GetItems()[id] }

// AddItem 按实例编号收入魂玉，编号无效或已存在时返回 false。
func (mgr *Mgr) AddItem(item *Item) bool {
	id := item.GetID()
	if mgr == nil || id == "" {
		return false
	}
	items := mgr.GetItems()
	if _, exists := items[id]; exists {
		return false
	}
	if items == nil {
		items = make(map[string]*Item)
		mgr.SetItems(items)
	}
	items[id] = item
	return true
}

// SetSlot 写入槽位的实例编号，卸下时删除记录，返回原实例编号。
func (mgr *Mgr) SetSlot(slot int32, instanceID string) string {
	slots := mgr.GetSlots()
	if slots == nil {
		slots = make(map[int32]string)
		mgr.SetSlots(slots)
	}
	previous := slots[slot]
	if instanceID == "" {
		delete(slots, slot)
	} else {
		slots[slot] = instanceID
	}
	return previous
}

// ApplyUpgrade 一起保存新等级和对应词条。
func (item *Item) ApplyUpgrade(level int32, affixes []*Affix) {
	item.SetLevel(level)
	item.SetAffixes(affixes)
}

// ReplaceAffix 用新词条替换已定位的词条。
func (item *Item) ReplaceAffix(index int, replacement *Affix) {
	item.GetAffixes()[index] = replacement
}

// ApplyRefinement 保存目标的新词条并移除已消耗的材料实例。
func (mgr *Mgr) ApplyRefinement(target, material string, affixes []*Affix) {
	mgr.Item(target).SetAffixes(affixes)
	delete(mgr.GetItems(), material)
}
