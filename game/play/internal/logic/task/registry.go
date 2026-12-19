package task

import (
	"time"

	"github.com/gogu-x/gogs/game/play/internal/logic/assets"
	"github.com/gogu-x/gogs/game/play/internal/player"
	"github.com/gogu-x/gogs/glconf"
	"github.com/gogu-x/gogs/ipb"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_task"
	tasklib "github.com/gogu-x/tree/task"
	"github.com/gogu-x/tree/tlog"
)

// 内置任务系统的分类，对应 TaskCfg.category 和协议 TaskCategory。
const (
	CategoryMain   = int32(pb.TaskCategory_TASK_CATEGORY_MAIN)   // 主线任务，按 next_id 链式推进。
	CategoryDaily  = int32(pb.TaskCategory_TASK_CATEGORY_DAILY)  // 每日任务，服务器本地每日 0 点重置。
	CategoryWeekly = int32(pb.TaskCategory_TASK_CATEGORY_WEEKLY) // 每周任务，服务器本地每周一 0 点重置。
)

// 内置任务系统在公共任务库中的名称，用于日志定位。
const (
	systemMain   tasklib.System = "play_main"   // 主线任务系统。
	systemDaily  tasklib.System = "play_daily"  // 每日任务系统。
	systemWeekly tasklib.System = "play_weekly" // 每周任务系统。
)

// builtinCategories 是内置任务系统的分类，按协议展示顺序排列，任务列表协议只包含这些分类。
var builtinCategories = []int32{CategoryMain, CategoryDaily, CategoryWeekly}

// init 注册主线、每日、每周三个内置任务系统，它们共用 TaskCfg 配置、TaskNtf 推送和通用奖励发放。
func init() {
	MustRegisterSystem(System{
		Category: CategoryMain,
		Name:     systemMain,
		State:    mainState,
		Sync:     syncMain,
		Grant:    grantTaskCfg,
		Notifier: taskNotifier{main: true},
	})
	MustRegisterSystem(System{
		Category: CategoryDaily,
		Name:     systemDaily,
		Hooks:    periodHooks{category: CategoryDaily},
		Period:   tasklib.Daily(nil, 0),
		State:    dailyState,
		Grant:    grantTaskCfg,
		Notifier: taskNotifier{},
	})
	MustRegisterSystem(System{
		Category: CategoryWeekly,
		Name:     systemWeekly,
		Hooks:    periodHooks{category: CategoryWeekly},
		Period:   tasklib.Weekly(nil, time.Monday, 0),
		State:    weeklyState,
		Grant:    grantTaskCfg,
		Notifier: taskNotifier{},
	})
}

// taskNotifier 推送单条内置任务的变化。
type taskNotifier struct {
	main bool // 主线领奖后从任务列表移除。
}

// Notify 向玩家推送任务的新状态或已移除的任务编号。
func (n taskNotifier) Notify(p *player.Player, change tasklib.Change) {
	instance := change.After
	removed := change.Kind == tasklib.Removed || change.Kind == tasklib.Expired
	if removed {
		instance = change.Before
		if n.main && instance.Status == tasklib.Rewarded {
			return // 主线领奖时已通知移除。
		}
	}
	ntf := &pb.TaskNtf{}
	if removed || (n.main && change.Kind == tasklib.Claimed) {
		ntf.Change = &pb.TaskNtf_RemovedTaskId{RemovedTaskId: int32(instance.ConfigID)}
	} else {
		ntf.Change = &pb.TaskNtf_Task{Task: buildState(instance)}
	}
	uid := p.GetUID()
	if ipb.PushToPlayer(uid, ntf) {
		tlog.Log.Info("[task/taskNotifier.Notify] 推送任务变化, task=%v kind=%v pid=%v", instance.ConfigID, change.Kind, uid)
	}
}

// grantTaskCfg 按 TaskCfg.rewards 发放内置任务奖励，配置不存在时返回 TASK_NOT_FOUND。
func grantTaskCfg(p *player.Player, instance tasklib.Instance) pb_common.ErrCode {
	cfg := glconf.GetTaskCfgNoErr(int32(instance.ConfigID))
	if cfg == nil {
		tlog.Log.Error("[task/grantTaskCfg] 任务配置不存在, task=%v pid=%v", instance.ConfigID, p.GetUID())
		return pb_common.ErrCode_TASK_NOT_FOUND
	}
	return assets.GrantRewards(p, cfg.GetRewards())
}

// periodHooks 在每日、每周任务进入新周期时按配置生成本周期任务。
type periodHooks struct {
	tasklib.BaseHooks
	category int32 // 生成的任务分类。
}

// Generate 返回指定分类全部有效任务配置对应的任务实例，任务类型未定义或目标无效的配置跳过并记录错误。
func (h periodHooks) Generate(tasklib.Owner, tasklib.Cycle) []tasklib.Instance {
	var instances []tasklib.Instance
	for _, cfg := range glconf.GetAllTaskCfg() {
		if cfg.GetCategory() != h.category {
			continue
		}
		if !validTask(cfg, h.category) {
			tlog.Log.Error("[task/Generate] 任务配置无效, 跳过, task=%v type=%v target=%v", cfg.GetCfgID(), cfg.GetTaskType(), cfg.GetTarget())
			continue
		}
		instances = append(instances, newInstance(cfg))
	}
	return instances
}

// newInstance 把一行任务配置转换为公共任务实例，实例编号和配置编号都使用任务编号。
func newInstance(cfg *glconf.TaskCfg) tasklib.Instance {
	params := make([]int64, 0, len(cfg.GetParams()))
	for _, v := range cfg.GetParams() {
		params = append(params, int64(v))
	}
	return tasklib.Instance{
		ID:       uint64(cfg.GetCfgID()),
		ConfigID: uint32(cfg.GetCfgID()),
		Goal:     uint32(cfg.GetTaskType()),
		Target:   cfg.GetTarget(),
		Params:   params,
	}
}
