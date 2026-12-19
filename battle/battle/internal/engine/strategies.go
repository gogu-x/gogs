package engine

import (
	"fmt"

	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
)

// UnitView is an immutable snapshot passed to pluggable battle policies.
type UnitView struct {
	ID       string
	Team     pb.BattleTeam
	Position int32
	HP       int64
	MaxHP    int64
	Attack   int64
	Defense  int64
	Alive    bool
}

type TargetQuery struct {
	Actor UnitView
	Units []UnitView
	Rule  pb.TargetRule
}

// TargetSelector maps configured target rules to stable unit IDs.
type TargetSelector interface{ Select(TargetQuery) []string }

// StatusInstance 表示某个单位身上的独立状态及刷新版本。
type StatusInstance struct {
	Config     StatusConfig // 状态配置。
	Remaining  int          // 剩余行动回合数。
	InstanceID uint64       // 本场战斗内唯一实例编号。
	SourceID   string       // 施加者实例编号。
	SkillID    string       // 来源技能编号。
	PassiveID  int32        // 最近一次施加或刷新该状态的被动编号。
	ExpireMs   int64        // 到期毫秒时间，回合模式为零。
	Version    uint64       // 刷新版本。
}
type StatusTickResult struct {
	Damage, Heal int64
}

// ActionRestrictions 区分动作开始后的跳过和接受输入前的限制。
type ActionRestrictions struct {
	SkipAction       bool // 已接受的行动消耗出手机会，但跳过技能结算。
	BlockGuard       bool // 拒绝开启架势。
	BlockActiveSkill bool // 拒绝施放主动技能。
}

// StatusHandler 提供状态查询、行动限制、属性修正和生命周期处理。
type StatusHandler interface {
	Has([]StatusInstance, pb.StatusType) bool
	Restrictions([]StatusInstance) ActionRestrictions
	Modifier([]StatusInstance) AttributeModifier
	Apply([]StatusInstance, StatusConfig) ([]StatusInstance, error)
	Tick(StatusInstance) StatusTickResult
	Expire([]StatusInstance) []StatusInstance
}

// StatusPolicy owns the behavior for one status kind within a registry.
type StatusPolicy interface {
	Apply([]StatusInstance, StatusConfig) ([]StatusInstance, error)
	Tick(StatusInstance) StatusTickResult
}

type EffectContext struct {
	Actor, Target UnitView
	Skill         SkillConfig
	Effect        EffectConfig
	Rules         Rules
	RNG           *RNG
}
type EffectResolution struct {
	Kind     pb.EffectType
	Amount   int64
	Critical bool
	Status   *StatusConfig
}

// EffectResolver calculates one effect; Battle remains responsible for state
// mutation and event sequencing.
type EffectResolver interface {
	Resolve(EffectContext) (EffectResolution, error)
	Apply(EffectApplyContext, EffectResolution) error
}

type EffectTarget interface {
	ID() string
	HP() int64
	MaxHP() int64
	SetHP(int64) // 实际写入生命值，Apply 成功后按本效果的生命变化通知被动。
	Statuses() []StatusInstance
	SetStatuses([]StatusInstance)
}

type EffectApplyContext struct {
	ActorID     string
	SkillID     string
	Target      EffectTarget
	Statuses    StatusHandler
	ApplyStatus func(StatusConfig) error // 将状态生命周期交给引擎的统一入口。
	// Emit 只负责输出战报，伤害和治疗以 Target.SetHP 的实际写入为准。
	Emit func(
		pb.BattleEventType, string, int64, int64, int64, EffectResolution,
	)
}

type SkillExecutionContext struct {
	Actor, Target UnitView
	Skill         SkillConfig
	Rules         Rules
	Effects       EffectResolver
	RNG           *RNG
}

// SkillExecutor expands a selected skill into resolved effects for one target.
// Engine applies results and owns timeline/event ordering.
type SkillExecutor interface {
	Execute(SkillExecutionContext) ([]EffectResolution, error)
}

type Strategies struct {
	Targets  TargetSelector
	Skills   SkillExecutor
	Effects  EffectResolver
	Statuses StatusHandler
}

// validate 检查引擎需要的策略是否全部配置。
func (s Strategies) validate() error {
	if s.Targets == nil {
		return fmt.Errorf("battle strategy is not configured: target selector")
	}
	if s.Skills == nil {
		return fmt.Errorf("battle strategy is not configured: skill executor")
	}
	if s.Effects == nil {
		return fmt.Errorf("battle strategy is not configured: effect resolver")
	}
	if s.Statuses == nil {
		return fmt.Errorf("battle strategy is not configured: status handler")
	}
	return nil
}
