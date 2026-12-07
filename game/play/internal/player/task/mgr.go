package task

import (
	"github.com/gogu-x/gogs/game/play/internal/player/asset"
	"github.com/gogu-x/gogs/game/play/internal/player/equipment"
	tasklib "github.com/gogu-x/tree/task"
)

// Player 提供任务模块需要的玩家内存数据，发奖所需的资源和装备模块也由它提供。
type Player interface {
	GetUID() uint64
	GetTaskMgr() *Mgr
	SetTaskMgr(*Mgr)
	GetAssetMgr() *asset.Mgr
	SetAssetMgr(*asset.Mgr)
	GetEquipmentMgr() *equipment.Mgr
	MarkDirty()
}

// Mgr 保存主线、每日、每周三个任务系统的存档，以及玩家加载后绑定的公共任务组件。
// +deepcopy-gen=true
type Mgr struct {
	Main   *tasklib.State `bson:"main"`   // 主线任务存档，只保留当前任务；全部完成后保留最后一个已领取任务。
	Daily  *tasklib.State `bson:"daily"`  // 每日任务存档，每日 0 点由公共任务库刷新。
	Weekly *tasklib.State `bson:"weekly"` // 每周任务存档，每周一 0 点由公共任务库刷新。
	// LoginDay 是最近一次计入登录任务的自然日开始时间戳（秒），保证登录任务每天只计一次。
	LoginDay int64 `bson:"login_day"`
	// hub 是玩家的任务事件入口，不存盘，加载时由 Open 重建，存盘快照中置空。
	// +deepcopy-gen:reset
	hub *tasklib.Hub
	// components 是任务分类到已绑定组件的映射，不存盘，加载时由 Open 重建，存盘快照中置空。
	// +deepcopy-gen:reset
	components map[int32]*tasklib.Component
	// changed 表示上次推送后任务有变化，由公共任务库 Changed 回调设置；未导出字段不存盘，快照按值复制不影响存档。
	changed bool
}

// New 创建三个系统均为空存档的任务数据。
func New() *Mgr {
	return &Mgr{Main: &tasklib.State{}, Daily: &tasklib.State{}, Weekly: &tasklib.State{}}
}

// GetHub 返回玩家的任务事件入口，未打开时返回 nil。
func (m *Mgr) GetHub() *tasklib.Hub {
	if m == nil {
		return nil
	}
	return m.hub
}

// GetLoginDay 返回最近一次计入登录任务的自然日开始时间戳。
func (m *Mgr) GetLoginDay() int64 {
	if m == nil {
		return 0
	}
	return m.LoginDay
}

// SetLoginDay 记录最近一次计入登录任务的自然日开始时间戳。
func (m *Mgr) SetLoginDay(day int64) { m.LoginDay = day }

// GetComponent 返回指定分类已绑定的任务组件，未打开或分类无效时返回 nil。
func (m *Mgr) GetComponent(category int32) *tasklib.Component {
	if m == nil {
		return nil
	}
	return m.components[category]
}

// states 返回各分类对应的存档，缺失的存档先补成空存档，供 Bind 使用。
func (m *Mgr) states() map[int32]*tasklib.State {
	if m.Main == nil {
		m.Main = &tasklib.State{}
	}
	if m.Daily == nil {
		m.Daily = &tasklib.State{}
	}
	if m.Weekly == nil {
		m.Weekly = &tasklib.State{}
	}
	return map[int32]*tasklib.State{CategoryMain: m.Main, CategoryDaily: m.Daily, CategoryWeekly: m.Weekly}
}

// resetRuntime 用新的事件入口和组件表替换运行期数据。
func (m *Mgr) resetRuntime() {
	m.hub = &tasklib.Hub{}
	m.components = make(map[int32]*tasklib.Component, len(registries))
}

// markChanged 记录任务有变化，待本次操作结束时推送。
func (m *Mgr) markChanged() {
	if m != nil {
		m.changed = true
	}
}

// takeChanged 返回上次推送后任务是否有变化，并清除变化标记。
func (m *Mgr) takeChanged() bool {
	if m == nil || !m.changed {
		return false
	}
	m.changed = false
	return true
}

// addComponent 记录已绑定的组件并挂到玩家事件入口。
func (m *Mgr) addComponent(category int32, component *tasklib.Component) {
	m.components[category] = component
	m.hub.Attach(component)
}
