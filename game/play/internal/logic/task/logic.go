package task

import (
	"time"

	"github.com/gogu-x/gogs/def"
	gameevent "github.com/gogu-x/gogs/game/event"
	"github.com/gogu-x/gogs/game/play/internal/player"
	taskdata "github.com/gogu-x/gogs/game/play/internal/player/task"
	"github.com/gogu-x/gogs/glconf"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_task"
	"github.com/gogu-x/tree/comm"
	tasklib "github.com/gogu-x/tree/task"
	"github.com/gogu-x/tree/tlog"
)

// Event 是发布给任务中心的事件：Goal 为全服任务类型编号，Count 为本次推进数量，Param 为条件参数。
type Event = tasklib.Event

// Open 在玩家数据加载后重建任务中心，把全部已注册系统的存档绑定为组件并挂到玩家事件入口，不修改存档、不标记存盘。
// 周期刷新和系统补任务在首次 Refresh 或 Publish 时执行；某个系统存档损坏时只记录错误并跳过该系统。
func Open(p *player.Player) {
	uid := p.GetUID()
	center := taskdata.NewCenter()
	p.SetTaskCenter(center)
	for _, system := range systems {
		desc := system.getDesc()
		category := desc.GetCategory()
		component, dropped, err := tasklib.Bind(system.getRegistry(), desc.GetState()(p), p)
		if err != nil {
			tlog.Log.Error("[task/Open] 任务存档绑定失败, category=%v system=%v err=%v pid=%v", category, desc.GetName(), err, uid)
			continue
		}
		if len(dropped) > 0 {
			tlog.Log.Info("[task/Open] 移除无效任务, category=%v dropped=%v pid=%v", category, len(dropped), uid)
		}
		center.AddComponent(category, component)
	}
}

// Refresh 补齐全部系统的周期刷新并执行各系统补任务规则，下发任务列表、领奖前调用；有变化时推送。
func Refresh(p *player.Player) {
	prepare(p, comm.NowUnix())
}

// Publish 刷新任务后向玩家全部任务系统发布任务事件，并转发给活动 Actor 推进活动任务；各系统动作成功后调用。
// Count 由调用方按本次动作的实际数量填写，必须大于零；登录请使用 PublishLogin。
func Publish(p *player.Player, event Event) {
	uid, goal, count, param := p.GetUID(), event.Goal, event.Count, event.Param
	if goal == 0 || count <= 0 {
		tlog.Log.Error("[task/Publish] 任务事件无效, goal=%v count=%v param=%v pid=%v", goal, count, param, uid)
		return
	}
	now := comm.NowUnix()
	prepare(p, now)
	p.GetTaskCenter().GetHub().Publish(event, now)
	if goal == def.TaskLogin {
		return
	}
	if !gameevent.PublishTask(uid, event) {
		tlog.Log.Error("[task/Publish] 活动任务事件投递失败, goal=%v count=%v param=%v pid=%v", goal, count, param, uid)
	}
}

// PublishLogin 玩家登录后记录登录时间并推进登录任务，同一自然日只计一次，与活动的有效登录天数口径一致。
// 活动根据玩家登录生命周期事件自行计数，这里不转发，避免重复计数。
func PublishLogin(p *player.Player) {
	uid, now, before := p.GetUID(), comm.Now(), p.GetLastLoginTime()
	after := now.Unix()
	p.SetLastLoginTime(after)
	p.MarkDirty()
	if comm.SameDay(now, time.Unix(before, 0)) {
		tlog.Log.Info("[task/PublishLogin] 同一自然日已计入登录任务, before=%v after=%v pid=%v", before, after, uid)
		return
	}
	Publish(p, Event{Goal: def.TaskLogin, Count: 1})
	tlog.Log.Info("[task/PublishLogin] 计入登录任务, before=%v after=%v pid=%v", before, after, uid)
}

// Claim 领取指定系统中一个任务的奖励，奖励由系统的 Grant 发放，成功后执行该系统的补任务规则。
// 任务不存在、未完成、已领取或发奖失败时返回对应错误码且不修改任务；有变化时推送。
func Claim(p *player.Player, category int32, id uint64) pb_common.ErrCode {
	uid := p.GetUID()
	system := findSystem(category)
	if system == nil {
		tlog.Log.Error("[task/Claim] 任务系统未注册, category=%v task=%v pid=%v", category, id, uid)
		return pb_common.ErrCode_TASK_NOT_FOUND
	}
	now := comm.NowUnix()
	component := p.GetTaskCenter().GetComponent(category)
	grantReward := system.getDesc().GetGrant()
	grantCode := pb_common.ErrCode_OK
	result := component.Claim(id, now, func(_ tasklib.Owner, instance tasklib.Instance) bool {
		grantCode = grantReward(p, instance)
		return grantCode == pb_common.ErrCode_OK
	})
	if result == tasklib.ClaimGrantFailed {
		tlog.Log.Error("[task/Claim] 任务奖励发放失败, category=%v task=%v code=%v pid=%v", category, id, grantCode, uid)
		return grantCode
	}
	if code := claimCode(result); code != pb_common.ErrCode_OK {
		tlog.Log.Info("[task/Claim] 任务不可领取, category=%v task=%v code=%v pid=%v", category, id, code, uid)
		return code
	}
	syncSystem(
		p,
		system,
		component,
		now,
	)
	tlog.Log.Info("[task/Claim] 领取任务奖励, category=%v task=%v pid=%v", category, id, uid)
	return pb_common.ErrCode_OK
}

// ClaimBuiltin 刷新内置任务并按配置编号领奖，成功时返回任务状态与本次奖励。
func ClaimBuiltin(p *player.Player, taskID int32) (*pb.TaskState, []*pb_common.RewardItem, pb_common.ErrCode) {
	Refresh(p)
	cfg := glconf.GetTaskCfgNoErr(taskID)
	if cfg == nil {
		return nil, nil, pb_common.ErrCode_TASK_NOT_FOUND
	}
	if cfg.GetTarget() <= 0 || len(cfg.GetRewards()) == 0 {
		return nil, nil, pb_common.ErrCode_CONFIG_UNAVAILABLE
	}
	if code := Claim(p, cfg.GetCategory(), uint64(cfg.GetCfgID())); code != pb_common.ErrCode_OK {
		return nil, nil, code
	}
	return BuildClaimed(p, cfg), cfg.GetRewards(), pb_common.ErrCode_OK
}

// prepare 首次直接调用业务时绑定任务中心，再刷新周期并补齐各系统任务。
func prepare(p *player.Player, now int64) {
	center := p.GetTaskCenter()
	if center == nil {
		Open(p)
		center = p.GetTaskCenter()
	}
	center.GetHub().Refresh(now)
	for _, system := range systems {
		syncSystem(
			p,
			system,
			center.GetComponent(system.getDesc().GetCategory()),
			now,
		)
	}
}

// syncSystem 对已绑定的组件执行系统的补任务规则，系统未提供规则或组件未绑定时跳过。
func syncSystem(
	p *player.Player,
	system *registeredSystem,
	component *tasklib.Component,
	now int64,
) {
	if sync := system.getDesc().GetSync(); sync != nil && component != nil {
		sync(p, component, now)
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
func syncMain(p *player.Player, component *tasklib.Component, now int64) {
	for _, instance := range component.Snapshot() {
		cfg := glconf.GetTaskCfgNoErr(int32(instance.ConfigID))
		if instance.Status != tasklib.Rewarded {
			if !validTask(cfg, CategoryMain) {
				component.Remove(instance.ID)
				tlog.Log.Info("[task/syncMain] 移除失效主线任务, task=%v goal=%v pid=%v", instance.ConfigID, instance.Goal, p.GetUID())
			}
			continue
		}
		if next := glconf.GetTaskCfgNoErr(cfg.GetNextID()); validTask(next, CategoryMain) {
			component.Remove(instance.ID)
			addMain(
				p,
				component,
				next,
				now,
			)
		}
	}
	if len(component.Snapshot()) == 0 {
		if first := firstMainTask(); first != nil {
			addMain(
				p,
				component,
				first,
				now,
			)
		}
	}
}

// validTask 判断任务配置存在、属于指定分类、任务类型为已定义的全服类型且目标值有效。
func validTask(cfg *glconf.TaskCfg, category int32) bool {
	return cfg != nil && cfg.GetCategory() == category && def.IsTaskType(uint32(cfg.GetTaskType())) && cfg.GetTarget() > 0
}

// addMain 开启一个主线任务并记录日志，任务配置无效时由公共任务库拒绝并记录错误。
func addMain(
	p *player.Player,
	component *tasklib.Component,
	cfg *glconf.TaskCfg,
	now int64,
) {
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
