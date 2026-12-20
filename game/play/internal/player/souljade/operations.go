package souljade

// Item 返回指定魂玉实例，存档中没有该实例时返回 nil。
func (mgr *Mgr) Item(id string) *Item { return mgr.GetItems()[id] }

// CanAddItem 判断魂玉实例能否入包，供单件写入和批量发放预检共用。
func (mgr *Mgr) CanAddItem(item *Item) bool {
	id := item.GetID()
	if mgr == nil || id == "" {
		return false
	}
	_, exists := mgr.GetItems()[id]
	return !exists
}

// AddItem 按实例编号收入魂玉，编号无效或已存在时返回 false。
func (mgr *Mgr) AddItem(item *Item) bool {
	if !mgr.CanAddItem(item) {
		return false
	}
	items := mgr.GetItems()
	if items == nil {
		items = make(map[string]*Item)
		mgr.SetItems(items)
	}
	items[item.GetID()] = item
	return true
}

// SetSlot 写入槽位的实例编号，卸下时删除记录。
func (mgr *Mgr) SetSlot(slot int32, instanceID string) {
	slots := mgr.GetSlots()
	if slots == nil {
		slots = make(map[int32]string)
		mgr.SetSlots(slots)
	}
	if instanceID == "" {
		delete(slots, slot)
	} else {
		slots[slot] = instanceID
	}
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

// StageRefinement 扣除材料并暂存待选词条，正在生效的词条不变。
func (mgr *Mgr) StageRefinement(target, material string, attribute int32, candidate *Affix) {
	item := mgr.Item(target)
	item.SetPendingAttribute(attribute)
	item.SetPendingMaterialID(material)
	item.SetPendingAffix(candidate)
	delete(mgr.GetItems(), material)
}

// ClearPendingRefinement 清除已处理的候选及其原词条编号、材料实例编号。
func (item *Item) ClearPendingRefinement() {
	item.SetPendingAttribute(0)
	item.SetPendingMaterialID("")
	item.SetPendingAffix(nil)
}
