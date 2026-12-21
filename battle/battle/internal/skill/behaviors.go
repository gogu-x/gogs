package skill

import (
	"github.com/gogu-x/gogs/glconf"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
)

// TargetSelector 将目标规则映射为有序存活单位编号。
type TargetSelector interface {
	Select(TargetQuery) []string
}

// EffectDefinition 描述直出配置效果的运行时类型和编译方式。
type EffectDefinition struct {
	Kind           pb.EffectType
	RequiresStatus bool
}

// EffectDefinitions 保存配置效果类型到运行时定义的映射。
type EffectDefinitions map[EffectType]EffectDefinition

// CoreHandler 绑定核心联动处理器及其所在时机（15 前置修饰 / 16 后置联动）。
type CoreHandler struct {
	Handler Handler
	Timing  EventType
}

// EventTrigger 是单个事件触发行为包的统一接口。
type EventTrigger interface {
	Match(ctx EventContext, owner EventUnit, relation EventRelation) bool
}

// EventRule 表示编译后的通用事件触发规则。
type EventRule interface {
	EventKind() EventKind
	SourceIDs() []int32
	Valid() bool
}

// EventState 保存单个单位的通用事件与核心共鸣触发状态。
type EventState interface {
	RecordPassive(id int32, nowMS int64) int32
	Match(id int32, rule EventRule, ctx EventContext, owner EventUnit, nowMS int64, rng interface{ Permille() int64 }) bool
}

// Behaviors 汇总上层目标选择、条件检测、事件触发与技能效果行为，由最外层注入底层 engine。
type Behaviors struct {
	Targets           TargetSelector
	OrderHealing      func(amounts []int64, less func(i, j int) bool) []int
	CompileCondition  func(timing EventType, policy CooldownPolicy, counter CounterType, rows []*glconf.BattleSkillConditionCfg) (PhaseCondition, error)
	CompileCharge     func(rows []*glconf.BattleSkillConditionCfg) (*ChargeRule, PhaseCondition, error)
	CompileEventRule  func(cfg *glconf.BattleSkillCfg, rows glconf.SkillTriggerRows, timing EventType, policy CooldownPolicy) (EventRule, error)
	MatchAttack       func(ctx EventContext, owner EventUnit, relation EventRelation) bool
	MatchDeath        func(ctx EventContext, owner EventUnit, relation EventRelation) bool
	NewEventState     func() EventState
	EffectDefinitions EffectDefinitions
	LookupAction      func(EffectType) Action
	LookupCore        func(EffectType) (CoreHandler, bool)
	LookupPhase       func(EffectType) Handler
	ValidPhase        func(kind EffectType, keys string, timing EventType, n int) bool
	EventEffect       func(useEventAmount, useMaxHP bool) Handler
}
