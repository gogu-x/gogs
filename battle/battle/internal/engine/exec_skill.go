package engine

import (
	"fmt"
	"github.com/gogu-x/gogs/battle/battle/internal/skill"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
	"math/bits"
)

// CommandSteps 取出编译时已验证的唯一出手规则，事件技能不会进入操作列表。
func (s SkillConfig) CommandSteps() []SkillStep {
	if len(s.Triggers) != 1 {
		return nil
	}
	r := s.Triggers[0]
	if r.Event != skill.EventBasicCommand && r.Event != skill.EventActiveCommand {
		return nil
	}
	return r.Steps
}

// executeSteps 统一执行指令、积攒和事件技能的效果，计算失败时整组取消，成功后按顺序结算。
func (sys *SkillSystem) executeSteps(actor, target *unit, skill SkillConfig, steps []SkillStep, resolver EffectResolver, source effectSource) {
	b := sys.battle
	results, err := b.setup.Strategies.Skills.Execute(SkillExecutionContext{
		Actor: b.unitView(actor), Target: b.unitView(target), Skill: skill, Steps: steps, Rules: b.setup.Rules, Effects: resolver, RNG: b.rng,
	})
	if err != nil {
		b.emit(pb.BattleEventType_BATTLE_EVENT_TYPE_ACTION_CANCELLED, actor.Config.InstanceID, target.Config.InstanceID, skill.ID, "",
			0, target.HP, target.HP, eventInfo{Reason: pb.BattleEventReason_BATTLE_EVENT_REASON_EFFECT_ERROR}, nil)
		return
	}
	for _, result := range results {
		b.applyResolution(actor, target, skill, result, resolver, source)
	}
}

// DefaultSkillExecutor 按配置顺序解析技能对单个目标的普通效果。
type DefaultSkillExecutor struct{}

// Execute 依次解析效果；战斗引擎负责应用结果和生成事件。
func (DefaultSkillExecutor) Execute(context SkillExecutionContext) ([]EffectResolution, error) {
	if context.Effects == nil {
		return nil, nil
	}
	results := make([]EffectResolution, 0, len(context.Steps))
	for _, step := range context.Steps {
		if step.Direct == nil {
			return results, invalid("step", "missing direct effect")
		}
		result, err := context.Effects.Resolve(EffectContext{
			Actor: context.Actor, Target: context.Target, Skill: context.Skill,
			Effect: *step.Direct, Rules: context.Rules, RNG: context.RNG,
		})
		if err != nil {
			return results, err
		}
		results = append(results, result)
	}
	return results, nil
}

// EffectHandlerFuncs 使用两个函数实现效果处理器。
type EffectHandlerFuncs struct {
	ResolveFunc func(EffectContext) (EffectResolution, error)    // 效果结算函数。
	ApplyFunc   func(EffectApplyContext, EffectResolution) error // 效果应用函数。
}

// Resolve 根据技能效果计算结算结果。
func (f EffectHandlerFuncs) Resolve(context EffectContext) (EffectResolution, error) {
	if f.ResolveFunc == nil {
		return EffectResolution{}, fmt.Errorf("effect resolve function is not configured")
	}
	return f.ResolveFunc(context)
}

// Apply 将结算结果应用到目标。
func (f EffectHandlerFuncs) Apply(context EffectApplyContext, result EffectResolution) error {
	if f.ApplyFunc == nil {
		return fmt.Errorf("effect apply function is not configured")
	}
	return f.ApplyFunc(context, result)
}

// EffectRegistry 根据效果类型分发处理器。
type EffectRegistry map[pb.EffectType]EffectResolver

// Resolve 根据技能效果计算结算结果。
func (r EffectRegistry) Resolve(context EffectContext) (EffectResolution, error) {
	handler := r[context.Effect.Kind]
	if handler == nil {
		return EffectResolution{}, fmt.Errorf("effect handler is not registered: kind=%d", context.Effect.Kind)
	}
	return handler.Resolve(context)
}

// Apply 将结算结果应用到目标。
func (r EffectRegistry) Apply(context EffectApplyContext, resolution EffectResolution) error {
	handler := r[resolution.Kind]
	if handler == nil {
		return fmt.Errorf("effect handler is not registered: kind=%d", resolution.Kind)
	}
	return handler.Apply(context, resolution)
}

// DefaultEffectResolver 返回内置效果的处理器注册表。
func DefaultEffectResolver() EffectRegistry {
	return EffectRegistry{
		pb.EffectType_EFFECT_TYPE_DAMAGE:       damageEffectHandler{kind: pb.EffectType_EFFECT_TYPE_DAMAGE},
		pb.EffectType_EFFECT_TYPE_HEAL:         healEffectHandler{},
		pb.EffectType_EFFECT_TYPE_APPLY_STATUS: statusEffectHandler{},
		pb.EffectType_EFFECT_TYPE_ICE_BURST:    damageEffectHandler{kind: pb.EffectType_EFFECT_TYPE_ICE_BURST},
		pb.EffectType_EFFECT_TYPE_THUNDER:      damageEffectHandler{kind: pb.EffectType_EFFECT_TYPE_THUNDER},
	}
}

type damageEffectHandler struct {
	kind pb.EffectType
}

// Resolve 计算指定类型伤害的伤害和暴击结果。
func (h damageEffectHandler) Resolve(context EffectContext) (EffectResolution, error) {
	return context.ResolveDamage(h.kind), nil
}

// Apply 扣除伤害造成的生命值并记录战报。
func (damageEffectHandler) Apply(context EffectApplyContext, result EffectResolution) error {
	return ApplyDamage(context, result)
}

type healEffectHandler struct{}

// Resolve 计算普通治疗量。
func (healEffectHandler) Resolve(context EffectContext) (EffectResolution, error) {
	return context.ResolveHeal(), nil
}

// Apply 增加目标生命值并写入治疗事件。
func (healEffectHandler) Apply(context EffectApplyContext, resolution EffectResolution) error {
	return ApplyHeal(context, resolution)
}

type healPercentHandler struct {
	eventAmount int64
	useMaxHP    bool
}

// Resolve 按千分比向下取整，保留乘法高位并将治疗量限制在目标缺失生命值内。
func (h healPercentHandler) Resolve(ctx EffectContext) (EffectResolution, error) {
	base := h.eventAmount
	if h.useMaxHP {
		base = ctx.Actor.MaxHP
	}
	hi, lo := bits.Mul64(uint64(base), uint64(ctx.Effect.CoefficientPermille))
	amount := uint64(ctx.Target.MaxHP - ctx.Target.HP)
	if hi < 1000 {
		value, _ := bits.Div64(hi, lo, 1000)
		amount = min(value, amount)
	}
	return EffectResolution{Kind: pb.EffectType_EFFECT_TYPE_HEAL, Amount: int64(amount)}, nil
}

// Apply 沿用普通治疗的生命写入与战报规则。
func (healPercentHandler) Apply(ctx EffectApplyContext, result EffectResolution) error {
	return ApplyHeal(ctx, result)
}

type statusEffectHandler struct{}

// Resolve 复制已编译的状态配置。
func (statusEffectHandler) Resolve(context EffectContext) (EffectResolution, error) {
	if context.Effect.Status == nil {
		return EffectResolution{}, fmt.Errorf("status config is not resolved: status_id=%s", context.Effect.StatusID)
	}
	status := *context.Effect.Status
	return EffectResolution{Kind: pb.EffectType_EFFECT_TYPE_APPLY_STATUS, Status: &status}, nil
}

// Apply 将回合状态与限时状态均交给状态系统，统一处理实例编号、续期与状态事件。
func (statusEffectHandler) Apply(context EffectApplyContext, resolution EffectResolution) error {
	if resolution.Status == nil {
		return fmt.Errorf("resolved status is missing")
	}
	if context.ApplyStatus == nil {
		return fmt.Errorf("状态 %s 缺少施加入口", resolution.Status.ID)
	}
	return context.ApplyStatus(*resolution.Status)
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
}

type EffectApplyContext struct {
	ActorID     string
	SkillID     string
	Target      EffectTarget
	ApplyStatus func(StatusConfig) error // 将状态生命周期交给引擎的统一入口。
	// Emit 只负责输出战报，伤害和治疗以 Target.SetHP 的实际写入为准。
	Emit func(
		pb.BattleEventType, string, int64, int64, int64, EffectResolution,
	)
}

type SkillExecutionContext struct {
	Steps         []SkillStep // 本次对该目标执行的效果，可以来自出手、积攒或事件响应。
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
