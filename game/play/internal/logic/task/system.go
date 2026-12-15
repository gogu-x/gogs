package task

import (
	"fmt"

	gameevent "github.com/gogu-x/gogs/game/event"
	"github.com/gogu-x/gogs/game/play/internal/player"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
	tasklib "github.com/gogu-x/tree/task"
)

// Notifier 在单条任务变化后向客户端推送该任务。
type Notifier interface {
	Notify(p *player.Player, change tasklib.Change) // Notify 推送本次变化，玩家不在线时可直接返回。
}

// System 描述一个接入任务中心的任务系统，在包 init 中通过 MustRegisterSystem 注册，所有玩家只读共享。
// 任务中心负责绑定、事件分发、周期刷新、变化推送和领奖流程；系统只提供存档位置、补任务规则、发奖和推送方式。
//
//go:generate accessor-gen
type System struct {
	Category int32                                                               // 系统分类编号，全局唯一且不为零。
	Name     tasklib.System                                                      // 系统名称，用于公共任务库日志定位。
	Hooks    tasklib.Hooks                                                       // 可选的系统回调（Initial、Generate、Changed），为 nil 时使用默认回调。
	Period   tasklib.Period                                                      // 可选的刷新周期，为 nil 时不自动刷新。
	State    func(p *player.Player) *tasklib.State                               // 返回玩家在该系统的任务存档，存档为空时须创建并挂到玩家数据上。
	Sync     func(p *player.Player, component *tasklib.Component, now int64)     // 可选，周期刷新后和领奖后调用，用于按业务规则补任务，例如主线推进。
	Grant    func(p *player.Player, instance tasklib.Instance) pb_common.ErrCode // 领奖时同步发奖，失败时必须保证资产没有变化。
	Notifier Notifier                                                            // 可选，任务有变化时用于推送；为 nil 时不推送。
}

// registeredSystem 是注册后的系统，保存描述和据此创建的公共任务注册表。
type registeredSystem struct {
	desc     System            // 系统描述。
	registry *tasklib.Registry // 任务中心包装回调后创建的公共任务注册表。
}

// goals 是全服任务类型的计数规则，所有系统共用。
var goals = mustGoals()

// systems 是已注册系统，按注册顺序保存，绑定和推送都按此顺序执行。
var systems []*registeredSystem

// mustGoals 用全服公共计数规则创建任务类型表，失败属于代码错误，直接 panic。
func mustGoals() *tasklib.Goals {
	g, err := tasklib.NewGoalsWithDefault(gameevent.AccumulateMatchAny)
	if err != nil {
		panic(err)
	}
	return g
}

// MustRegisterSystem 注册一个任务系统，只能在包 init 中调用；分类为零或重复、缺少名称、存档或发奖函数时 panic。
func MustRegisterSystem(desc System) {
	category := desc.GetCategory()
	if category == 0 || desc.GetName() == "" || desc.GetState() == nil || desc.GetGrant() == nil {
		panic(fmt.Sprintf("任务系统描述不完整, category=%v name=%v", category, desc.GetName()))
	}
	if findSystem(category) != nil {
		panic(fmt.Sprintf("任务系统分类重复, category=%v name=%v", category, desc.GetName()))
	}
	var options []tasklib.Option
	if period := desc.GetPeriod(); period != nil {
		options = append(options, tasklib.WithPeriod(period))
	}
	registry, err := tasklib.NewRegistry(desc.GetName(), goals, newCenterHooks(desc), options...)
	if err != nil {
		panic(err)
	}
	addSystem(&registeredSystem{desc: desc, registry: registry})
}

// addSystem 追加一个已注册系统。
func addSystem(system *registeredSystem) {
	systems = append(systems, system)
}

// findSystem 返回指定分类的已注册系统，未注册时返回 nil。
func findSystem(category int32) *registeredSystem {
	for _, system := range systems {
		if system.getDesc().GetCategory() == category {
			return system
		}
	}
	return nil
}

// getDesc 返回系统描述。
func (s *registeredSystem) getDesc() *System { return &s.desc }

// getRegistry 返回系统的公共任务注册表。
func (s *registeredSystem) getRegistry() *tasklib.Registry { return s.registry }

// centerHooks 包装系统回调：先执行系统自己的回调，再推送当前任务的变化。
type centerHooks struct {
	inner    tasklib.Hooks // 系统自己的回调。
	notifier Notifier      // 单任务变化的推送方式，为 nil 时跳过。
}

// newCenterHooks 用系统描述创建包装回调，系统未提供回调时使用公共任务库默认回调。
func newCenterHooks(desc System) centerHooks {
	inner := desc.GetHooks()
	if inner == nil {
		inner = tasklib.BaseHooks{}
	}
	return centerHooks{inner: inner, notifier: desc.GetNotifier()}
}

// Initial 委托系统回调计算任务初始进度。
func (h centerHooks) Initial(owner tasklib.Owner, instance tasklib.Instance) (int64, bool) {
	return h.inner.Initial(owner, instance)
}

// Generate 委托系统回调生成新周期的任务。
func (h centerHooks) Generate(owner tasklib.Owner, cycle tasklib.Cycle) []tasklib.Instance {
	return h.inner.Generate(owner, cycle)
}

// Changed 执行系统回调后立即推送本次任务变化。
func (h centerHooks) Changed(owner tasklib.Owner, change tasklib.Change) {
	h.inner.Changed(owner, change)
	if p, ok := owner.(*player.Player); ok && h.notifier != nil {
		h.notifier.Notify(p, change)
	}
}
