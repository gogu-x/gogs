package souljade

// Affix stores a server-generated stat modifier.
// +deepcopy-gen=true
//
//go:generate accessor-gen
type Affix struct {
	Attribute int32 `bson:"attribute"` // Supported battle attribute identifier.
	Permille  int32 `bson:"permille"`  // Additive growth in permille.
}

// Item stores one owned soul jade instance.
// +deepcopy-gen=true
//
//go:generate accessor-gen
type Item struct {
	ID                string   `bson:"id"`                            // Unique instance identifier.
	ConfigID          int32    `bson:"config_id"`                     // Definition identifier.
	Level             int32    `bson:"level"`                         // Configured progression level.
	Affixes           []*Affix `bson:"affixes"`                       // Active rolled modifiers.
	PendingAttribute  int32    `bson:"pending_attribute,omitempty"`   // 待确认洗练的原词条编号。
	PendingMaterialID string   `bson:"pending_material_id,omitempty"` // 已消费的材料实例，确认时核对本次洗练。
	PendingAffix      *Affix   `bson:"pending_affix,omitempty"`       // 已生成但未生效的候选，旧存档为空。
}

// AddAffix 添加新解锁的养成词条。
func (item *Item) AddAffix(affix *Affix) { item.Affixes = append(item.GetAffixes(), affix) }

// Mgr stores owned instances, materials and generic slots.
// +deepcopy-gen=true
//
//go:generate accessor-gen
type Mgr struct {
	Items map[string]*Item `bson:"items"` // Owned instances.
	Slots map[int32]string `bson:"slots"` // Slot-to-instance references.
}

// NewEmpty 创建不包含魂玉和材料的初始模块。
func NewEmpty() *Mgr {
	return &Mgr{Items: make(map[string]*Item), Slots: make(map[int32]string)}
}
