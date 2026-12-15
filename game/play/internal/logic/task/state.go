package task

import (
	"github.com/gogu-x/gogs/game/play/internal/player"
	taskdata "github.com/gogu-x/gogs/game/play/internal/player/task"
	tasklib "github.com/gogu-x/tree/task"
)

// mgrOf 返回玩家的内置任务存档，未初始化时创建并挂到玩家数据上。
func mgrOf(p *player.Player) *taskdata.Mgr {
	if m := p.GetTaskMgr(); m != nil {
		return m
	}
	m := taskdata.New()
	p.SetTaskMgr(m)
	return m
}

// mainState 返回主线任务存档，缺失时补成空存档。
func mainState(p *player.Player) *tasklib.State {
	return mgrOf(p).MainState()
}

// dailyState 返回每日任务存档，缺失时补成空存档。
func dailyState(p *player.Player) *tasklib.State {
	return mgrOf(p).DailyState()
}

// weeklyState 返回每周任务存档，缺失时补成空存档。
func weeklyState(p *player.Player) *tasklib.State {
	return mgrOf(p).WeeklyState()
}
