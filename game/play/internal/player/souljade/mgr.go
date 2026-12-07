package souljade

import (
	"github.com/gogu-x/gogs/game/play/internal/player/asset"
	"github.com/gogu-x/gogs/game/play/internal/player/attr"
	"github.com/gogu-x/gogs/game/play/internal/player/role"
)

// Player 提供魂玉模块需要的玩家内存数据。
type Player interface {
	GetUID() uint64
	GetRoleMgr() *role.Mgr
	GetSoulJadeMgr() *Mgr
	GetAssetMgr() *asset.Mgr
	GetAttrMgr() *attr.Mgr
	MarkDirty()
}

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
	ID       string   `bson:"id"`        // Unique instance identifier.
	ConfigID int32    `bson:"config_id"` // Definition identifier.
	Level    int32    `bson:"level"`     // Configured progression level.
	Affixes  []*Affix `bson:"affixes"`   // Active rolled modifiers.
}

// AddAffix adds a generated modifier.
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
