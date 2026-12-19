package equipment

// Item 保存装备模块管理的单件装备及其养成数据。
// +deepcopy-gen=true
type Item struct {
	ID          string `bson:"id"`           // 装备实例 ID。
	ConfigID    int32  `bson:"config_id"`    // 装备配置 ID。
	Slot        int32  `bson:"slot"`         // 装备槽位。
	Level       int32  `bson:"level"`        // 装备等级。
	RefineLevel int32  `bson:"refine_level"` // 装备精炼等级。
}

// Mgr 管理玩家拥有的装备实例。
// +deepcopy-gen=true
type Mgr struct {
	Items map[string]*Item `bson:"items"` // 玩家拥有的装备实例。
}

// New 创建空的装备管理器。
func New() *Mgr { return &Mgr{Items: make(map[string]*Item)} }

// CanAddItem 判断装备实例能否入包，供单件写入和批量发放预检共用。
func (m *Mgr) CanAddItem(item *Item) bool {
	if m == nil || item == nil || item.ID == "" {
		return false
	}
	_, exists := m.Items[item.ID]
	return !exists
}

// AddItem 按实例编号收入装备，拒绝无效编号和已存在的装备。
func (m *Mgr) AddItem(item *Item) bool {
	if !m.CanAddItem(item) {
		return false
	}
	if m.Items == nil {
		m.Items = make(map[string]*Item)
	}
	m.Items[item.ID] = item
	return true
}

// Get 返回管理器持有的指定装备实例。
func (m *Mgr) Get(id string) (*Item, bool) {
	if m == nil || id == "" {
		return nil, false
	}
	item, ok := m.Items[id]
	if !ok || item == nil || item.ID != id {
		return nil, false
	}
	return item, true
}

// CountByConfigID 统计玩家拥有的同配置装备件数，包含已穿戴的装备。
func (m *Mgr) CountByConfigID(configID int32) int64 {
	if m == nil || configID <= 0 {
		return 0
	}
	var count int64
	for _, item := range m.Items {
		if item.GetConfigID() == configID {
			count++
		}
	}
	return count
}

// GetItems 返回新的列表，其中的指针指向管理器持有的装备实例。
func (m *Mgr) GetItems() []*Item {
	if m == nil {
		return nil
	}
	items := make([]*Item, 0, len(m.Items))
	for _, item := range m.Items {
		if item != nil {
			items = append(items, item)
		}
	}
	return items
}

// GetID 返回装备实例编号。
func (item *Item) GetID() string {
	if item == nil {
		return ""
	}
	return item.ID
}

// GetConfigID 返回装备配置编号。
func (item *Item) GetConfigID() int32 {
	if item == nil {
		return 0
	}
	return item.ConfigID
}

// GetSlot 返回装备槽位。
func (item *Item) GetSlot() int32 {
	if item == nil {
		return 0
	}
	return item.Slot
}

// GetLevel 返回装备等级。
func (item *Item) GetLevel() int32 {
	if item == nil {
		return 0
	}
	return item.Level
}

// GetRefineLevel 返回装备精炼等级。
func (item *Item) GetRefineLevel() int32 {
	if item == nil {
		return 0
	}
	return item.RefineLevel
}
