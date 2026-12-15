package task

import tasklib "github.com/gogu-x/tree/task"

// Mgr 保存主线、每日、每周三个内置任务系统的存档；运行期组件由玩家的任务中心持有。
// +deepcopy-gen=true
//
//go:generate accessor-gen
type Mgr struct {
	Main   *tasklib.State `bson:"main"`   // 主线任务存档，只保留当前任务；全部完成后保留最后一个已领取任务。
	Daily  *tasklib.State `bson:"daily"`  // 每日任务存档，每日 0 点由公共任务库刷新。
	Weekly *tasklib.State `bson:"weekly"` // 每周任务存档，每周一 0 点由公共任务库刷新。
}

// New 创建三个系统均为空存档的任务数据。
func New() *Mgr {
	return &Mgr{Main: &tasklib.State{}, Daily: &tasklib.State{}, Weekly: &tasklib.State{}}
}

// MainState 返回主线任务存档，缺失时创建并挂回管理器。
func (m *Mgr) MainState() *tasklib.State {
	return ensureState(m.GetMain(), m.SetMain)
}

// DailyState 返回每日任务存档，缺失时创建并挂回管理器。
func (m *Mgr) DailyState() *tasklib.State {
	return ensureState(m.GetDaily(), m.SetDaily)
}

// WeeklyState 返回每周任务存档，缺失时创建并挂回管理器。
func (m *Mgr) WeeklyState() *tasklib.State {
	return ensureState(m.GetWeekly(), m.SetWeekly)
}

// ensureState 返回已有存档；存档为空时创建空存档并通过 set 挂回任务数据。
func ensureState(state *tasklib.State, set func(*tasklib.State)) *tasklib.State {
	if state != nil {
		return state
	}
	state = &tasklib.State{}
	set(state)
	return state
}
