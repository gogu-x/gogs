package asset

import "github.com/gogu-x/gogs/glconf"

// Mgr 保存玩家全部公共资源余额，资源编号对应 ItemCfg.id。
// +deepcopy-gen=true
type Mgr struct {
	Assets map[uint64]int64 `bson:"assets"` // 资源编号到余额。
	// changed 记录上次推送后余额发生变化的资源编号，不存盘，存盘快照中置空。
	// +deepcopy-gen:reset
	changed map[uint64]struct{}
}

// ItemCfg.type 取值：普通资源按数量保存在公共资源，装备和魂玉按实例保存在各自模块。
const (
	ItemTypeNormal    = 1 // 普通资源。
	ItemTypeEquipment = 2 // 装备。
	ItemTypeSoulJade  = 3 // 魂玉。
)

// New 创建公共资源模块，并按 ItemCfg.initial_count 发放新玩家的初始普通资源。
func New() *Mgr {
	m := &Mgr{}
	for _, item := range glconf.GetAllItemCfg() {
		if item.GetCfgID() > 0 && item.GetType() == ItemTypeNormal && item.GetInitialCount() > 0 {
			m.Add(uint64(item.GetCfgID()), item.GetInitialCount())
		}
	}
	m.changed = nil
	return m
}

// Add 增加指定资源的余额，并记录为待推送的变化。
func (m *Mgr) Add(id uint64, value int64) {
	if m.Assets == nil {
		m.Assets = make(map[uint64]int64)
	}
	m.Assets[id] += value
	m.markChanged(id)
}

// Del 扣除指定资源的余额，并记录为待推送的变化，调用前须确认余额足够。
func (m *Mgr) Del(id uint64, value int64) {
	if m.Assets == nil {
		m.Assets = make(map[uint64]int64)
	}
	m.Assets[id] -= value
	m.markChanged(id)
}

// Get 返回指定资源的余额，模块为空或资源不存在时返回 0。
func (m *Mgr) Get(id uint64) int64 {
	if m == nil {
		return 0
	}
	return m.Assets[id]
}

// markChanged 记录余额发生变化的资源编号，供下次推送增量使用。
func (m *Mgr) markChanged(id uint64) {
	if m.changed == nil {
		m.changed = make(map[uint64]struct{})
	}
	m.changed[id] = struct{}{}
}
