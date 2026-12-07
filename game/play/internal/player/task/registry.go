package task

import (
	"fmt"
	"time"

	gameevent "github.com/gogu-x/gogs/game/event"
	"github.com/gogu-x/gogs/glconf"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_task"
	tasklib "github.com/gogu-x/tree/task"
	"github.com/gogu-x/tree/tlog"
)

// 任务分类，对应 TaskCfg.category 和协议 TaskCategory。
const (
	CategoryMain   = int32(pb.TaskCategory_TASK_CATEGORY_MAIN)   // 主线任务，按 next_id 链式推进。
	CategoryDaily  = int32(pb.TaskCategory_TASK_CATEGORY_DAILY)  // 每日任务，服务器本地每日 0 点重置。
	CategoryWeekly = int32(pb.TaskCategory_TASK_CATEGORY_WEEKLY) // 每周任务，服务器本地每周一 0 点重置。
)

// 公共任务库中的系统名称，用于日志定位。
const (
	systemMain   tasklib.System = "play_main"   // 主线任务系统。
	systemDaily  tasklib.System = "play_daily"  // 每日任务系统。
	systemWeekly tasklib.System = "play_weekly" // 每周任务系统。
)

// registries 是各任务分类的公共任务注册表，启动时创建，所有玩家只读共享。
var registries = mustRegistries()

// mustRegistries 用全服公共计数规则创建主线、每日、每周注册表，参数非法属于代码错误，直接 panic。
func mustRegistries() map[int32]*tasklib.Registry {
	goals, err := tasklib.NewGoalsWithDefault(gameevent.AccumulateMatchAny)
	if err != nil {
		panic(err)
	}
	main, errMain := tasklib.NewRegistry(systemMain, goals, notifyHooks{})
	daily, errDaily := tasklib.NewRegistry(
		systemDaily,
		goals,
		periodHooks{category: CategoryDaily},
		tasklib.WithPeriod(tasklib.Daily(nil, 0)),
	)
	weekly, errWeekly := tasklib.NewRegistry(
		systemWeekly,
		goals,
		periodHooks{category: CategoryWeekly},
		tasklib.WithPeriod(tasklib.Weekly(nil, time.Monday, 0)),
	)
	if errMain != nil || errDaily != nil || errWeekly != nil {
		panic(fmt.Sprintf("创建任务注册表失败: %v %v %v", errMain, errDaily, errWeekly))
	}
	return map[int32]*tasklib.Registry{CategoryMain: main, CategoryDaily: daily, CategoryWeekly: weekly}
}

// notifyHooks 在任务新增、推进、领取、删除或过期后记录变化，由操作结束时统一推送任务通知。
type notifyHooks struct {
	tasklib.BaseHooks
}

// Changed 记录所属玩家的任务有变化；owner 为 Bind 时传入的玩家。
func (notifyHooks) Changed(owner tasklib.Owner, _ tasklib.Change) {
	if p, ok := owner.(Player); ok {
		p.GetTaskMgr().markChanged()
	}
}

// periodHooks 在每日、每周任务进入新周期时按配置生成本周期任务，并记录任务变化。
type periodHooks struct {
	notifyHooks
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
