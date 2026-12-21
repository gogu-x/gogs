package engine

import (
	"github.com/gogu-x/gogs/battle/battle/internal/skill"
	"github.com/gogu-x/gogs/glconf"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
)

var activeBehaviors skill.Behaviors

// RegisterBehaviors 由最外层装配点注入上层目标选择、条件检测、事件触发与技能效果行为包。
func RegisterBehaviors(b skill.Behaviors) {
	activeBehaviors = b
	defaultCompiler = NewCompiler()
}

// 以下类型别名将 skill / targeting / condition / effect / trigger 的公开契约桥接到 engine。
type (
	EventType         = skill.EventType
	ConditionType     = skill.ConditionType
	EffectType        = skill.EffectType
	CooldownPolicy    = skill.CooldownPolicy
	CounterType       = skill.CounterType
	ConditionScope    = skill.ConditionScope
	Compare           = skill.Compare
	EventKind         = skill.EventKind
	EventRelation     = skill.EventRelation
	EventUnit         = skill.EventUnit
	EventStatus       = skill.EventStatus
	EventContext      = skill.EventContext
	PassiveStage      = skill.PassiveStage
	StatusBonus       = skill.StatusBonus
	AttributeModifier = skill.AttributeModifier
	UnitView          = skill.UnitView
	TargetQuery       = skill.TargetQuery
	ActionConfig      = skill.ActionConfig
	ChargeRule        = skill.ChargeRule
	DeferredDamage    = skill.DeferredDamage
	AuraState         = skill.AuraState
	MarkRecord        = skill.MarkRecord
	PhaseCondition    = skill.PhaseCondition
	SkillHandler      = skill.Handler
	Action            = skill.Action

	TriggerRule       = skill.EventRule
	TriggerState      = skill.EventState
	EffectDefinition  = skill.EffectDefinition
	EffectDefinitions = skill.EffectDefinitions
	CoreHandler       = skill.CoreHandler
)

// EventKindOf 将通用触发时机转换为结算事件。
func EventKindOf(t EventType) EventKind { return skill.EventKindOf(t) }

// NewActionConfig 按参数名组装通用效果参数。
func NewActionConfig(keys []string, values []int64) (*ActionConfig, error) {
	return skill.NewActionConfig(keys, values)
}

// ScalePermille 按千分比向下取整。
func ScalePermille(value, permille int64) int64 { return skill.ScalePermille(value, permille) }

// CompareRatio 比较两个非负分数。
func CompareRatio(x, a, y, c int64) int { return skill.CompareRatio(x, a, y, c) }

// chargeAdd 按有效命中数逐次累加积攒值。
func chargeAdd(current, threshold, gain int64, hits int) int64 {
	return skill.ChargeAdd(current, threshold, gain, hits)
}

// chanceMatch 判断千分比概率。
func chanceMatch(permille int32, rng interface{ Permille() int64 }) bool {
	return skill.ChanceMatch(permille, rng)
}

// DefaultTargetSelector 返回注入的目标选择策略。
func DefaultTargetSelector() TargetSelector { return activeBehaviors.Targets }

// DefaultEffectDefinitions 返回注入的直出效果定义。
func DefaultEffectDefinitions() EffectDefinitions { return activeBehaviors.EffectDefinitions }

// LookupAction 返回配置指定的通用效果。
func LookupAction(kind EffectType) Action { return activeBehaviors.LookupAction(kind) }

// LookupCoreEffect 返回核心效果处理器及其时机。
func LookupCoreEffect(kind EffectType) (CoreHandler, bool) { return activeBehaviors.LookupCore(kind) }

// LookupPhaseEffect 按效果类型返回同步阶段处理器。
func LookupPhaseEffect(kind EffectType) SkillHandler { return activeBehaviors.LookupPhase(kind) }

// ValidPhase 校验同步阶段效果参数和上下文。
func ValidPhase(kind EffectType, keys string, timing EventType, n int) bool {
	return activeBehaviors.ValidPhase(kind, keys, timing, n)
}

// EventEffect 为通用事件的普通效果生成处理器。
func EventEffect(useEventAmount, useMaxHP bool) SkillHandler {
	return activeBehaviors.EventEffect(useEventAmount, useMaxHP)
}

// CompilePhaseCondition 编译同步阶段条件规则。
func CompilePhaseCondition(timing EventType, policy CooldownPolicy, counter CounterType, rows []*glconf.BattleSkillConditionCfg) (PhaseCondition, error) {
	return activeBehaviors.CompileCondition(timing, policy, counter, rows)
}

// CompileChargeCondition 编译积攒条件规则。
func CompileChargeCondition(rows []*glconf.BattleSkillConditionCfg) (*ChargeRule, PhaseCondition, error) {
	return activeBehaviors.CompileCharge(rows)
}

// compileEventConditions 编译通用事件条件规则。
func compileEventConditions(cfg *glconf.BattleSkillCfg, rows glconf.SkillTriggerRows, timing EventType, policy CooldownPolicy) (TriggerRule, error) {
	return activeBehaviors.CompileEventRule(cfg, rows, timing, policy)
}

// matchAttackEvent 判断本次行动能否触发攻击类被动。
func matchAttackEvent(ctx EventContext, owner EventUnit, relation EventRelation) bool {
	return activeBehaviors.MatchAttack(ctx, owner, relation)
}

// matchDeathEvent 判断本次死亡能否触发死亡类被动。
func matchDeathEvent(ctx EventContext, owner EventUnit, relation EventRelation) bool {
	return activeBehaviors.MatchDeath(ctx, owner, relation)
}

// triggerState 按需初始化单位的通用事件触发状态。
func (u *unit) triggerState() TriggerState {
	if u.triggers == nil {
		u.triggers = activeBehaviors.NewEventState()
	}
	return u.triggers
}

// toSkillUnit 将 PhaseUnit 转换为 skill.Unit，零值返回 nil。
func toSkillUnit(u PhaseUnit) skill.Unit {
	if u.u == nil {
		return nil
	}
	return u
}

// fromSkillUnit 将 skill.Unit 还原为 PhaseUnit。
func fromSkillUnit(u skill.Unit) PhaseUnit {
	if u == nil {
		return PhaseUnit{}
	}
	return u.(PhaseUnit)
}

// toSkillUnits 批量转换 PhaseUnit 切片为 skill.Unit 切片。
func toSkillUnits(units []PhaseUnit) []skill.Unit {
	if len(units) == 0 {
		return nil
	}
	out := make([]skill.Unit, len(units))
	for i, u := range units {
		out[i] = u
	}
	return out
}

// fromSkillUnits 批量转换 skill.Unit 切片为 PhaseUnit 切片。
func fromSkillUnits(units []skill.Unit) []PhaseUnit {
	if len(units) == 0 {
		return nil
	}
	out := make([]PhaseUnit, len(units))
	for i, u := range units {
		out[i] = fromSkillUnit(u)
	}
	return out
}

// SameTeam 判断两个单位是否属于同一阵营。
func (u PhaseUnit) SameTeam(other skill.Unit) bool {
	o := fromSkillUnit(other)
	return u.u != nil && o.u != nil && u.u.Config.Team == o.u.Config.Team
}

// --- PhaseContext 实现 skill.Context 接口 ---

// OwnerUnit 返回当前技能持有者。
func (c *PhaseContext) OwnerUnit() skill.Unit { return toSkillUnit(c.Owner) }

// TargetUnit 返回本次作用目标。
func (c *PhaseContext) TargetUnit() skill.Unit { return toSkillUnit(c.Target) }

// SetTargetUnit 更新本次作用目标。
func (c *PhaseContext) SetTargetUnit(u skill.Unit) { c.Target = fromSkillUnit(u) }

// ActorUnit 返回产生事件的单位。
func (c *PhaseContext) ActorUnit() skill.Unit { return toSkillUnit(c.Actor) }

// SkillID 返回当前技能编号。
func (c *PhaseContext) SkillID() int32 { return c.ID }

// Params 返回按等级调整后的只读参数切片。
func (c *PhaseContext) Params() []int64 { return c.P }

// ActionCfg 返回当前通用效果的参数配置。
func (c *PhaseContext) ActionCfg() *ActionConfig { return c.Step.Config }

// EventSnap 返回通用事件快照。
func (c *PhaseContext) EventSnap() EventContext { return c.Event }

// CurrentStage 返回当前被动执行阶段。
func (c *PhaseContext) CurrentStage() PassiveStage { return c.Stage }

// IsApplied 返回当前步骤是否已报告生效。
func (c *PhaseContext) IsApplied() bool { return c.Applied }

// SetApplied 设置当前步骤是否已报告生效。
func (c *PhaseContext) SetApplied(v bool) { c.Applied = v }

// GetAmount 返回本次结算数值。
func (c *PhaseContext) GetAmount() int64 { return c.Amount }

// SetAmount 修改本次结算数值。
func (c *PhaseContext) SetAmount(v int64) { c.Amount = v }

// GetDuration 返回本次持续毫秒数。
func (c *PhaseContext) GetDuration() int64 { return c.Duration }

// SetDuration 修改本次持续毫秒数。
func (c *PhaseContext) SetDuration(v int64) { c.Duration = v }

// GetHP 返回受击后生命快照。
func (c *PhaseContext) GetHP() int64 { return c.HP }

// IsCounter 返回是否为反击。
func (c *PhaseContext) IsCounter() bool { return c.Counter }

// IsBlocked 返回是否已格挡。
func (c *PhaseContext) IsBlocked() bool { return c.Blocked }

// IsBroken 返回护盾是否被击破。
func (c *PhaseContext) IsBroken() bool { return c.Broken }

// IsSoloAtEvent 返回事件发生时是否为单人。
func (c *PhaseContext) IsSoloAtEvent() bool { return c.SoloAtEvent }

// GetSourceID 返回来源技能编号。
func (c *PhaseContext) GetSourceID() int32 { return c.SourceID }

// HitTargets 返回本次命中的目标列表。
func (c *PhaseContext) HitTargets() []skill.Unit { return toSkillUnits(c.Hits) }

// CurrentSkillID 返回当前触发技能的字符串编号。
func (c *PhaseContext) CurrentSkillID() string {
	if c.Skill == nil {
		return ""
	}
	return c.Skill.ID
}

// SkillHasHeal 判断当前施法是否包含治疗步骤。
func (c *PhaseContext) SkillHasHeal() bool {
	if c.Skill == nil {
		return false
	}
	for _, s := range c.Skill.CommandSteps() {
		if s.Direct != nil && s.Direct.Kind == pb.EffectType_EFFECT_TYPE_HEAL {
			return true
		}
	}
	return false
}

// HealScalePtr 返回受疗修正系数指针。
func (c *PhaseContext) HealScalePtr() *int64 { return c.HealScale }

// IsDispelled 返回是否驱散成功。
func (c *PhaseContext) IsDispelled() bool { return c.Dispelled }

// SetDispelled 设置驱散结果标记。
func (c *PhaseContext) SetDispelled(v bool) { c.Dispelled = v }

// IsImmune 返回目标是否免控。
func (c *PhaseContext) IsImmune() bool { return c.Immune }

// SetImmune 设置目标免控标记。
func (c *PhaseContext) SetImmune(v bool) { c.Immune = v }

// CurrentAura 返回当前状态光环视图。
func (c *PhaseContext) CurrentAura() *skill.AuraInfo {
	if c.Aura == nil {
		return nil
	}
	return &c.Aura.AuraInfo
}

// SetAura 更新当前上下文绑定的光环状态，优先绑定目标身上的真实状态实例以便 RemoveAura 精确匹配。
func (c *PhaseContext) SetAura(a *skill.AuraInfo) {
	if a == nil {
		c.Aura = nil
		return
	}
	if c.Aura != nil && &c.Aura.AuraInfo == a {
		return
	}
	if own := c.ownAura(); own != nil && (&own.AuraInfo == a || own.AuraInfo == *a) {
		c.Aura = own
		return
	}
	c.Aura = &PassiveAura{AuraInfo: *a}
}

// Allies 返回存活友方单位列表。
func (c *PhaseContext) Allies(exclude skill.Unit) []skill.Unit {
	return toSkillUnits(c.allies(fromSkillUnit(exclude)))
}

// Enemies 返回存活敌方单位列表。
func (c *PhaseContext) Enemies(exclude skill.Unit, low bool) []skill.Unit {
	return toSkillUnits(c.enemies(fromSkillUnit(exclude), low))
}

// Lowest 返回血量最低的友方单位。
func (c *PhaseContext) Lowest(exclude skill.Unit) skill.Unit {
	return toSkillUnit(c.lowest(fromSkillUnit(exclude)))
}

// Injured 返回受伤友方单位列表。
func (c *PhaseContext) Injured(limit int64) []skill.Unit {
	return toSkillUnits(c.injured(limit))
}

// LongestCooldown 查找剩余冷却最长的主动技能。
func (c *PhaseContext) LongestCooldown(target skill.Unit, except string) (string, int64) {
	return c.Longest(fromSkillUnit(target), except)
}

// OwnAura 返回当前目标上属于本技能持有者的光环视图。
func (c *PhaseContext) OwnAura() *skill.AuraInfo {
	a := c.ownAura()
	if a == nil {
		return nil
	}
	return &a.AuraInfo
}

// StatusValue 返回目标上本技能对应状态的数值。
func (c *PhaseContext) StatusValue(target skill.Unit) int64 {
	return c.statusValue(fromSkillUnit(target))
}

// OpenWindow 登记配合窗口截止时间。
func (c *PhaseContext) OpenWindow(duration int64, byTarget bool) {
	OpenSkillWindow(c, duration, byTarget)
}

// WithinWindow 查询配合窗口是否有效。
func (c *PhaseContext) WithinWindow(byTarget bool) bool {
	return WithinSkillWindow(c, byTarget)
}

// CloseWindow 关闭已消耗的配合窗口。
func (c *PhaseContext) CloseWindow(byTarget bool) { CloseSkillWindow(c, byTarget) }

// Protected 查询目标是否处于共享保护期。
func (c *PhaseContext) Protected() bool { return SkillProtected(c) }

// Protect 登记目标共享保护期。
func (c *PhaseContext) Protect(duration int64) { ProtectSkillTarget(c, duration) }

// FindCastPartner 查找可配对的施法记录下标。
func (c *PhaseContext) FindCastPartner() int { return FindCastPartner(c) }

// RecordCast 更新或消耗施法配对记录。
func (c *PhaseContext) RecordCast(window int64, matched bool) { RecordSkillCast(c, window, matched) }

// Notice 推送本技能触发提示。
func (c *PhaseContext) Notice(target skill.Unit) { c.NoticeAs(target, c.ID) }

// NoticeAs 按指定技能编号推送提示。
func (c *PhaseContext) NoticeAs(target skill.Unit, id int32) { c.noticeAs(fromSkillUnit(target), id) }

// Buff 施加属性增益或减益。
func (c *PhaseContext) Buff(target skill.Unit, duration int64, mod AttributeModifier) {
	c.buffAs(fromSkillUnit(target), c.ID, duration, mod)
}

// BuffAs 按指定技能编号施加属性状态。
func (c *PhaseContext) BuffAs(target skill.Unit, id int32, duration int64, mod AttributeModifier) {
	c.buffAs(fromSkillUnit(target), id, duration, mod)
}

// Shield 为目标施加护盾。
func (c *PhaseContext) Shield(target skill.Unit, amount, duration int64) {
	c.shield(fromSkillUnit(target), amount, duration)
}

// Attack 结算追加攻击。
func (c *PhaseContext) Attack(target skill.Unit, coef int64, crit bool) {
	c.attack(fromSkillUnit(target), coef, crit)
}

// Base 计算攻防差千分比基础值。
func (c *PhaseContext) Base(target skill.Unit, coef int64) int64 {
	return c.base(fromSkillUnit(target), coef)
}

// Hurt 结算追加伤害。
func (c *PhaseContext) Hurt(target skill.Unit, amount int64) { c.hurt(fromSkillUnit(target), amount) }

// Heal 结算治疗并返回实际回血量。
func (c *PhaseContext) Heal(target skill.Unit, amount int64, direct bool) int64 {
	return c.heal(fromSkillUnit(target), amount, direct)
}

// HealingAmount 计算受疗修正后的预期治疗量。
func (c *PhaseContext) HealingAmount(target skill.Unit, raw int64) int64 {
	return c.healingAmount(fromSkillUnit(target), raw)
}

// GroupHeal 对多目标执行群体治疗。
func (c *PhaseContext) GroupHeal(targets []skill.Unit, amount int64) bool {
	return c.groupHeal(fromSkillUnits(targets), amount)
}

// Hot 为目标施加持续治疗。
func (c *PhaseContext) Hot(target skill.Unit, amount, seconds int64) {
	c.hot(fromSkillUnit(target), amount, seconds)
}

// Clean 净化目标身上的负面状态。
func (c *PhaseContext) Clean(target skill.Unit) bool { return c.clean(fromSkillUnit(target)) }

// Shorten 缩短目标指定技能的冷却时间。
func (c *PhaseContext) Shorten(target skill.Unit, skillID string, duration int64) {
	c.shorten(fromSkillUnit(target), skillID, duration)
}

// GrantBonus 为目标施加限时加成状态。
func (c *PhaseContext) GrantBonus(target skill.Unit, duration int64, kind StatusBonus, value int64) {
	c.grantBonus(fromSkillUnit(target), duration, kind, value)
}

// ReserveHit 为目标保留下一次出手的附加伤害或追击。
func (c *PhaseContext) ReserveHit(target skill.Unit, duration int64, kind StatusBonus, value int64, priority int, dispelWith int32) {
	c.reserveHit(fromSkillUnit(target), duration, kind, value, priority, dispelWith)
}

// ApplyAura 在目标上施加被动光环状态。
func (c *PhaseContext) ApplyAura(target skill.Unit, a *skill.AuraInfo, duration int64, kind pb.StatusType) {
	c.applyAura(fromSkillUnit(target), &PassiveAura{AuraInfo: *a}, duration, kind)
}

// TransferAura 将现有光环转移到新目标。
func (c *PhaseContext) TransferAura(target skill.Unit, a skill.AuraInfo) {
	copied := PassiveAura{AuraInfo: a}
	if c.Aura != nil {
		copied.owner, copied.id, copied.shield, copied.bonus, copied.priority, copied.dispelWith =
			c.Aura.owner, c.Aura.id, c.Aura.shield, c.Aura.bonus, c.Aura.priority, c.Aura.dispelWith
	}
	c.transferAura(fromSkillUnit(target), copied)
}

// StepBonusDamagePermille 返回当前步骤的核心追加伤害系数。
func (c *PhaseContext) StepBonusDamagePermille() int64 {
	if c.Step == nil {
		return 0
	}
	return c.Step.BonusDamagePermille
}

// StepHealCoefficientPermille 返回当前步骤的治疗系数。
func (c *PhaseContext) StepHealCoefficientPermille() int64 {
	if c.Step == nil {
		return 0
	}
	return c.Step.HealCoefficientPermille
}

// StepBonusChargeGain 返回当前步骤的额外积攒增量。
func (c *PhaseContext) StepBonusChargeGain() int64 {
	if c.Step == nil {
		return 0
	}
	return c.Step.BonusChargeGain
}

// StepExtraChancePermille 返回当前步骤的额外触发概率。
func (c *PhaseContext) StepExtraChancePermille() int32 {
	if c.Step == nil {
		return 0
	}
	return c.Step.ExtraChancePermille
}

// StepDamageCoefficientPermille 返回当前步骤的追加伤害系数。
func (c *PhaseContext) StepDamageCoefficientPermille() int64 {
	if c.Step == nil {
		return 0
	}
	return c.Step.DamageCoefficientPermille
}

// StepReportType 返回当前步骤的战报效果类型。
func (c *PhaseContext) StepReportType() pb.EffectType {
	if c.Step == nil {
		return pb.EffectType_EFFECT_TYPE_UNSPECIFIED
	}
	return c.Step.ReportType
}

// StepTargetRule 返回当前步骤的目标规则。
func (c *PhaseContext) StepTargetRule() pb.TargetRule {
	if c.Step == nil {
		return pb.TargetRule_TARGET_RULE_UNSPECIFIED
	}
	return c.Step.TargetRule
}

// StepHasStatus 判断当前步骤是否带有预设状态。
func (c *PhaseContext) StepHasStatus() bool { return c.Step != nil && c.Step.Status != nil }

// ApplyStepStatus 按状态目标规则施加当前步骤的状态。
func (c *PhaseContext) ApplyStepStatus() { c.ApplyStatus() }

// ApplyStepDamage 按当前步骤系数结算追加伤害。
func (c *PhaseContext) ApplyStepDamage(kind pb.EffectType, _ bool) {
	c.ApplyDamage(damageEffectHandler{kind: kind})
}

// ApplyStepHealSelf 按当前步骤系数治疗自身。
func (c *PhaseContext) ApplyStepHealSelf() {
	if c.Step != nil && c.Step.HealCoefficientPermille > 0 {
		c.Apply(pb.TargetRule_TARGET_RULE_SELF, EffectConfig{Kind: pb.EffectType_EFFECT_TYPE_HEAL, CoefficientPermille: c.Step.HealCoefficientPermille})
	}
}

// ApplyStepDirect 执行通用事件的普通或百分比治疗直出效果。
func (c *PhaseContext) ApplyStepDirect(useEventAmount, useMaxHP bool) {
	step := c.Step
	if step == nil || step.Direct == nil {
		return
	}
	if useEventAmount || useMaxHP {
		c.ApplyWith(step.TargetRule, *step.Direct, healPercentHandler{eventAmount: c.Event.Amount, useMaxHP: useMaxHP})
		return
	}
	c.Apply(step.TargetRule, *step.Direct)
}
