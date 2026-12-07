package task

import (
	"github.com/gogu-x/gogs/def"
	gameevent "github.com/gogu-x/gogs/game/event"
	"github.com/gogu-x/gogs/game/play/internal/player/asset"
	"github.com/gogu-x/gogs/glconf"
	"github.com/gogu-x/gogs/ipb"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_task"
	"github.com/gogu-x/tree/comm"
	tasklib "github.com/gogu-x/tree/task"
	"github.com/gogu-x/tree/tlog"
)

// Open 在玩家数据加载后绑定主线、每日、每周任务组件并挂到玩家事件入口，不修改存档、不标记存盘。
// 周期刷新和主线推进在首次 Refresh 或 Publish 时执行；某个分类存档损坏时只记录错误并跳过该分类。
func Open(p Player) {
	uid := p.GetUID()
	m := p.GetTaskMgr()
	if m == nil {
		m = New()
		p.SetTaskMgr(m)
	}
	m.resetRuntime()
	for category, state := range m.states() {
		component, dropped, err := tasklib.Bind(registries[category], state, p)
		if err != nil {
			tlog.Log.Error("[task/Open] 任务存档绑定失败, category=%v err=%v pid=%v", category, err, uid)
			continue
		}
		if len(dropped) > 0 {
			tlog.Log.Info("[task/Open] 移除无效任务, category=%v dropped=%v pid=%v", category, len(dropped), uid)
		}
		m.addComponent(category, component)
	}
}

// Refresh 补齐每日、每周任务的周期刷新并推进主线任务链，下发任务列表、领奖前调用；有变化时推送任务通知。
func Refresh(p Player) {
	prepare(p, comm.NowUnix())
	pushChanges(p)
}

// Event 是发布给任务系统的事件：Goal 为全服任务类型编号，Count 为本次推进数量，Param 为条件参数。
type Event = tasklib.Event

// Publish 刷新任务后向玩家全部任务系统发布任务事件，并转发给活动 Actor 推进活动任务；各系统动作成功后调用。
// Count 由调用方按本次动作的实际数量填写，必须大于零；登录请使用 PublishLogin。
func Publish(p Player, event Event) {
	uid := p.GetUID()
	if event.GetGoal() == 0 || event.GetCount() <= 0 {
		tlog.Log.Error("[task/Publish] 任务事件无效, goal=%v count=%v param=%v pid=%v", event.GetGoal(), event.GetCount(), event.GetParam(), uid)
		return
	}
	now := comm.NowUnix()
	prepare(p, now)
	p.GetTaskMgr().GetHub().Publish(event, now)
	pushChanges(p)
	if event.GetGoal() == def.TaskLogin {
		return
	}
	if !gameevent.PublishTask(uid, event) {
		tlog.Log.Error("[task/Publish] 活动任务事件投递失败, goal=%v count=%v param=%v pid=%v", event.GetGoal(), event.GetCount(), event.GetParam(), uid)
	}
}

// PublishLogin 玩家登录后推进登录任务，同一自然日只计一次，与活动的有效登录天数口径一致。
// 活动根据玩家登录生命周期事件自行计数，这里不转发，避免重复计数。
func PublishLogin(p Player) {
	m := p.GetTaskMgr()
	day, _ := comm.DayBounds(comm.Now())
	if before := m.GetLoginDay(); day <= before {
		return
	}
	m.SetLoginDay(day)
	p.MarkDirty()
	Publish(p, Event{Goal: def.TaskLogin, Count: 1})
	tlog.Log.Info("[task/PublishLogin] 计入登录任务, day=%v pid=%v", day, p.GetUID())
}

// prepare 执行周期刷新并保证当前主线任务存在，使事件不会因任务尚未创建而丢失。
func prepare(p Player, now int64) {
	p.GetTaskMgr().GetHub().Refresh(now)
	syncMain(p, now)
}

// Claim 通过公共任务组件领取任务奖励，奖励按 TaskCfg.rewards 发放；主线领取后切换到下一个主线任务。
// 调用前须由 ctl 校验配置存在且有奖励；任务不存在、未完成、已领取或发奖失败时返回对应错误码且不修改任务。
func Claim(p Player, cfg *glconf.TaskCfg) pb_common.ErrCode {
	uid, id, category := p.GetUID(), cfg.GetCfgID(), cfg.GetCategory()
	defer pushChanges(p)
	grantCode := pb_common.ErrCode_OK
	grant := func(tasklib.Owner, tasklib.Instance) bool {
		grantCode = asset.GrantRewards(p, cfg.GetRewards())
		return grantCode == pb_common.ErrCode_OK
	}
	now := comm.NowUnix()
	result := p.GetTaskMgr().GetComponent(category).Claim(uint64(id), now, grant)
	if result == tasklib.ClaimGrantFailed {
		tlog.Log.Error("[task/Claim] 任务奖励发放失败, task=%v code=%v pid=%v", id, grantCode, uid)
		return grantCode
	}
	if code := claimCode(result); code != pb_common.ErrCode_OK {
		return code
	}
	if category == CategoryMain {
		syncMain(p, now)
	}
	tlog.Log.Info("[task/Claim] 领取任务奖励, task=%v category=%v pid=%v", id, category, uid)
	return pb_common.ErrCode_OK
}

// pushChanges 在任务有变化时向玩家推送全部分类的当前任务列表；玩家不在线时不推送。
// 各对外操作结束时调用一次，同一次操作内的多次变化合并为一条通知。
func pushChanges(p Player) {
	if !p.GetTaskMgr().takeChanged() {
		return
	}
	ntf := &pb.TaskNtf{Tasks: BuildList(p, 0)}
	if ipb.PushToPlayer(p.GetUID(), ntf) {
		tlog.Log.Info("[task/pushChanges] 推送任务变化, tasks=%v pid=%v", len(ntf.GetTasks()), p.GetUID())
	}
}

// claimCode 把公共任务库的领取结果转换为错误码，发奖失败由调用方单独处理。
func claimCode(result tasklib.ClaimResult) pb_common.ErrCode {
	switch result {
	case tasklib.ClaimOK:
		return pb_common.ErrCode_OK
	case tasklib.ClaimNotFound,
		tasklib.ClaimExpired:
		return pb_common.ErrCode_TASK_NOT_FOUND
	case tasklib.ClaimNotFinished:
		return pb_common.ErrCode_TASK_NOT_COMPLETED
	case tasklib.ClaimRewarded:
		return pb_common.ErrCode_TASK_ALREADY_CLAIMED
	default:
	}
	return pb_common.ErrCode_UNKNOWN
}

// syncMain 推进主线任务链：先移除配置已删除或任务类型已废弃的未领取主线，没有主线任务时开启第一个有效主线；
// 当前任务已领取且配置了有效的下一个任务时，删除已领取任务并开启下一个。
// 最后一个任务领取后保留在存档中作为主线完成标记，后续配置追加了 next_id 时可继续推进；已领取任务不因配置失效被移除，避免重复发奖。
func syncMain(p Player, now int64) {
	component := p.GetTaskMgr().GetComponent(CategoryMain)
	if component == nil {
		return
	}
	for _, instance := range component.Snapshot() {
		cfg := glconf.GetTaskCfgNoErr(int32(instance.GetConfigID()))
		if instance.GetStatus() != tasklib.Rewarded {
			if !validTask(cfg, CategoryMain) {
				component.Remove(instance.GetID())
				tlog.Log.Info("[task/syncMain] 移除失效主线任务, task=%v goal=%v pid=%v", instance.GetConfigID(), instance.GetGoal(), p.GetUID())
			}
			continue
		}
		if next := glconf.GetTaskCfgNoErr(cfg.GetNextID()); validTask(next, CategoryMain) {
			component.Remove(instance.GetID())
			addMain(p, component, next, now)
		}
	}
	if len(component.Snapshot()) == 0 {
		if first := firstMainTask(); first != nil {
			addMain(p, component, first, now)
		}
	}
}

// validTask 判断任务配置存在、属于指定分类、任务类型为已定义的全服类型且目标值有效。
func validTask(cfg *glconf.TaskCfg, category int32) bool {
	return cfg != nil && cfg.GetCategory() == category && def.IsTaskType(uint32(cfg.GetTaskType())) && cfg.GetTarget() > 0
}

// addMain 开启一个主线任务并记录日志，任务配置无效时由公共任务库拒绝并记录错误。
func addMain(p Player, component *tasklib.Component, cfg *glconf.TaskCfg, now int64) {
	if component.Add(newInstance(cfg), now) {
		tlog.Log.Info("[task/addMain] 开启主线任务, task=%v pid=%v", cfg.GetCfgID(), p.GetUID())
	}
}

// firstMainTask 返回编号最小的有效主线任务配置，没有时返回 nil。
func firstMainTask() *glconf.TaskCfg {
	var first *glconf.TaskCfg
	for _, cfg := range glconf.GetAllTaskCfg() {
		if validTask(cfg, CategoryMain) && (first == nil || cfg.GetCfgID() < first.GetCfgID()) {
			first = cfg
		}
	}
	return first
}
