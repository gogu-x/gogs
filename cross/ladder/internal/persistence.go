package internal

import (
	"time"

	"github.com/gogu-x/tree"
	"github.com/gogu-x/tree/timer"
)

const (
	// seasonSaveTickerType 是赛季文档定期存盘使用的定时器类型编号。
	seasonSaveTickerType = timer.TimerType(3001)
	// playerSaveTickerType 是玩家天梯档案定期存盘使用的定时器类型编号。
	playerSaveTickerType = timer.TimerType(3002)
)

// seasonPersistenceModel 将内存中的当前天梯赛季文档适配到 MongoDB 异步存盘框架。
type seasonPersistenceModel struct {
	mgr *Manager // 所属天梯赛管理 Actor 指针。
}

// GetCollection 返回赛季文档集合名。
func (m *seasonPersistenceModel) GetCollection() string { return "ladder_season" }

// GetPrototype 返回赛季文档原型类型指针。
func (m *seasonPersistenceModel) GetPrototype() interface{} { return (*SeasonDoc)(nil) }

// GetIDField 返回赛季文档的主键字段名。
func (m *seasonPersistenceModel) GetIDField() string { return "_id" }

// GetKey 从赛季文档对象中提取主键。
func (m *seasonPersistenceModel) GetKey(data interface{}) interface{} {
	if doc, ok := data.(*SeasonDoc); ok && doc != nil {
		return doc.ID
	}
	return nil
}

// Clone 创建独立的赛季文档存盘快照。
func (m *seasonPersistenceModel) Clone(data interface{}) interface{} {
	if doc, ok := data.(*SeasonDoc); ok && doc != nil {
		return doc.Clone()
	}
	return nil
}

// Range 遍历需要落盘的脏赛季文档。
func (m *seasonPersistenceModel) Range(cb func(interface{}) bool) {
	if m.mgr != nil && m.mgr.season != nil && m.mgr.season.Dirty {
		cb(m.mgr.season)
	}
}

// GetSaveInterval 返回赛季文档的定期存盘间隔。
func (m *seasonPersistenceModel) GetSaveInterval() time.Duration { return time.Minute }

// AfterSave 在版本号未被新修改覆盖时清除赛季文档脏标记。
func (m *seasonPersistenceModel) AfterSave(_ tree.Context, data interface{}) error {
	if snap, ok := data.(*SeasonDoc); ok && snap != nil && m.mgr != nil && m.mgr.season != nil {
		if m.mgr.season.revision == snap.revision {
			m.mgr.season.Dirty = false
		}
	}
	return nil
}

// MackDirty 返回指定赛季文档当前是否需要落盘。
func (m *seasonPersistenceModel) MackDirty(data interface{}) bool {
	doc, ok := data.(*SeasonDoc)
	return ok && doc != nil && doc.Dirty
}

// GetTickerType 返回赛季存盘定时器的类型标识。
func (m *seasonPersistenceModel) GetTickerType() timer.TimerType { return seasonSaveTickerType }

// playerPersistenceModel 将内存中的玩家天梯档案映射适配到 MongoDB 异步存盘框架。
type playerPersistenceModel struct {
	mgr *Manager // 所属天梯赛管理 Actor 指针。
}

// GetCollection 返回玩家天梯档案文档集合名。
func (m *playerPersistenceModel) GetCollection() string { return "ladder_player" }

// GetPrototype 返回玩家天梯档案原型类型指针。
func (m *playerPersistenceModel) GetPrototype() interface{} { return (*PlayerDoc)(nil) }

// GetIDField 返回玩家天梯档案的主键字段名。
func (m *playerPersistenceModel) GetIDField() string { return "_id" }

// GetKey 从玩家天梯档案对象中提取文档主键。
func (m *playerPersistenceModel) GetKey(data interface{}) interface{} {
	if doc, ok := data.(*PlayerDoc); ok && doc != nil {
		return doc.ID
	}
	return nil
}

// Clone 创建独立的玩家天梯档案存盘快照。
func (m *playerPersistenceModel) Clone(data interface{}) interface{} {
	if doc, ok := data.(*PlayerDoc); ok && doc != nil {
		return doc.Clone()
	}
	return nil
}

// Range 遍历当前内存中所有待落盘的脏玩家天梯档案。
func (m *playerPersistenceModel) Range(cb func(interface{}) bool) {
	if m.mgr == nil {
		return
	}
	for _, doc := range m.mgr.players {
		if doc != nil && doc.Dirty {
			if !cb(doc) {
				return
			}
		}
	}
}

// GetSaveInterval 返回玩家天梯档案的定期存盘间隔。
func (m *playerPersistenceModel) GetSaveInterval() time.Duration { return time.Minute }

// AfterSave 在版本号仍为最新时清除对应玩家天梯档案的脏标记。
func (m *playerPersistenceModel) AfterSave(_ tree.Context, data interface{}) error {
	if snap, ok := data.(*PlayerDoc); ok && snap != nil && m.mgr != nil {
		if current := m.mgr.players[snap.ID]; current != nil && current.revision == snap.revision {
			current.Dirty = false
		}
	}
	return nil
}

// MackDirty 返回指定玩家天梯档案当前是否需要落盘。
func (m *playerPersistenceModel) MackDirty(data interface{}) bool {
	doc, ok := data.(*PlayerDoc)
	return ok && doc != nil && doc.Dirty
}

// GetTickerType 返回玩家天梯档案存盘定时器的类型标识。
func (m *playerPersistenceModel) GetTickerType() timer.TimerType { return playerSaveTickerType }
