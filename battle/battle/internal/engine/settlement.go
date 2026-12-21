package engine

import (
	"github.com/gogu-x/gogs/battle/battle/internal/skill"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
	"math"
)

// Settlement 统一处理生命变化、护盾吸收与结算后的事件通知。
type Settlement struct {
	battle       *Battle
	lifestealing bool
	onDamage     []func(EventContext)
	onHeal       []func(EventContext)
}

// adjustHPForGrant 战中装备增加生命上限时保留原有损血量，属性调整不属于治疗。
func (s *Settlement) adjustHPForGrant(actor *unit, missing int64) {
	target := effectTarget{unit: actor}
	target.SetHP(actor.Config.MaxHP - missing)
}

// effectSource 保存一次结算的来源。只有原技能持有命中记录，周期效果保留状态实例。
type effectSource struct {
	buffID     int32 // 积攒型自身 Buff 触发时写入其编号，用于匹配对应词条增伤；派生技能不计入。
	hit        *strike
	passive    *passiveReport
	modifiers  []int32
	skillID    string
	phaseID    int32
	status     *StatusInstance
	directHeal bool
}

// applyResolution 让出手、积攒和联动效果沿用各自的应用策略，结算结果由实际生命变化决定。
func (s *Settlement) applyResolution(actor, target *unit, skill SkillConfig, resolution EffectResolution, handler EffectResolver, source effectSource) {
	source.skillID, source.directHeal = skill.ID, true
	if hit := source.hit; hit != nil && resolution.Kind == pb.EffectType_EFFECT_TYPE_DAMAGE {
		resolution.Amount = strikeDamage(resolution.Amount, hit.blocked, hit.counter)
	}
	s.settle(actor, target, source, resolution, handler.Apply)
}

// dealDamage 结算追加或持续伤害，不生成原技能命中记录。
func (s *Settlement) dealDamage(actor, target *unit, id int32, amount int64, critical bool, status *StatusInstance) {
	if amount <= 0 {
		return
	}
	origin := effectSource{phaseID: id, status: status}
	damage := EffectResolution{Kind: pb.EffectType_EFFECT_TYPE_DAMAGE, Amount: amount, Critical: critical}
	s.settle(actor, target, origin, damage, ApplyDamage)
}

// heal 结算指定来源的治疗，返回未计溢出的实际恢复量。
func (s *Settlement) heal(owner, target *unit, id int32, amount int64, direct bool, status *StatusInstance) int64 {
	if amount <= 0 {
		return 0
	}
	origin := effectSource{phaseID: id, status: status, directHeal: direct}
	heal := EffectResolution{Kind: pb.EffectType_EFFECT_TYPE_HEAL, Amount: amount}
	return s.settle(owner, target, origin, heal, ApplyHeal)
}

// settlePeriodic 同一跳先扣血再回血，来源已离场时仍记录状态和生命变化。
func (s *Settlement) settlePeriodic(target *unit, status StatusInstance, result StatusTickResult) {
	actor := s.battle.byID[status.SourceID]
	origin := effectSource{skillID: status.SkillID, status: &status}
	if result.Damage > 0 {
		damage := EffectResolution{Kind: pb.EffectType_EFFECT_TYPE_DAMAGE, Amount: result.Damage}
		s.settle(actor, target, origin, damage, ApplyDamage)
	}
	if result.Heal > 0 {
		heal := EffectResolution{Kind: pb.EffectType_EFFECT_TYPE_HEAL, Amount: result.Heal}
		s.settle(actor, target, origin, heal, ApplyHeal)
	}
}

// settle 按增减益、护盾和暂缓、实际写入、生命事件、破盾和救援的次序结算单个效果。
func (s *Settlement) settle(actor, target *unit, source effectSource, result EffectResolution, apply func(EffectApplyContext, EffectResolution) error) int64 {
	if target == nil || !target.alive() {
		return 0
	}
	b := s.battle
	var broken []*PassiveAura
	switch result.Kind {
	case pb.EffectType_EFFECT_TYPE_DAMAGE, pb.EffectType_EFFECT_TYPE_ICE_BURST, pb.EffectType_EFFECT_TYPE_THUNDER:
		// 暂缓量已经在原命中时结算增伤和吸收，后续每跳只扣除本次分摊量。
		deferred := source.status != nil && source.status.Config.phase != nil && source.status.Config.phase.Wound != nil
		if actor != nil && !deferred {
			result.Amount = actor.damageAgainst(target, result.Amount, source.buffID)
			if b.hasPhaseSkills || len(target.Statuses) > 0 {
				broken = s.beforeDamage(actor, target, &result, source.hit)
			}
		}
	case pb.EffectType_EFFECT_TYPE_HEAL:
		if b.hasPhaseSkills || len(target.Statuses) > 0 {
			result.Amount = s.healingAmount(target, result.Amount)
		}
	}

	applied := &effectTarget{unit: target}
	ctx := s.applyContext(actor, applied, source)
	if err := apply(ctx, result); err != nil {
		b.emit(pb.BattleEventType_BATTLE_EVENT_TYPE_ACTION_CANCELLED, ctx.ActorID, target.Config.InstanceID, source.skillID, "",
			0, target.HP, target.HP, eventInfo{Reason: pb.BattleEventReason_BATTLE_EVENT_REASON_EFFECT_ERROR}, nil)
		return 0
	}

	// 保留联动改变生命之前的快照，格挡和反击必须在通知受伤事件前生效。
	hpAfter, delta := target.HP, applied.hpDelta
	directHit := source.hit != nil && result.Kind == pb.EffectType_EFFECT_TYPE_DAMAGE
	if directHit {
		if b.hasPhaseSkills {
			b.SkillSystem.onDirectHit(actor, target, source.hit, applied.report, -delta, result.Critical)
		}
		if delta < 0 {
			source.hit.confirm(actor, target, applied.report)
		}
	}
	s.notifyHealth(actor, target, source, delta, result.Critical)
	for _, shield := range broken {
		s.onShieldEnd(target, shield, true)
	}
	if directHit && b.hasPhaseSkills {
		b.SkillSystem.onAfterDamage(target, source.hit, hpAfter, -delta)
	}
	return delta
}

// applyContext 封装本次生命写入、状态施加和战报来源，自定义处理器可独立选择写入和展示。
func (s *Settlement) applyContext(actor *unit, applied *effectTarget, source effectSource) EffectApplyContext {
	b := s.battle
	var actorID string
	if actor != nil {
		actorID = actor.Config.InstanceID
	} else if source.status != nil {
		actorID = source.status.SourceID
	}
	return EffectApplyContext{
		ActorID: actorID, SkillID: source.skillID, Target: applied,
		ApplyStatus: func(config StatusConfig) error {
			return b.applyStatusFrom(actor, applied.unit, source.skillID, config, source.passive)
		},
		Emit: func(kind pb.BattleEventType, status string, amount, before, after int64, effect EffectResolution) {
			info := eventInfo{EffectType: effect.Kind, Critical: effect.Critical}
			if effect.Status != nil {
				info.StatusType = effect.Status.Kind
			}
			if source.status != nil {
				status, info.StatusType = source.status.Config.ID, source.status.Config.Kind
				if source.status.Config.phase == nil {
					// 普通周期战报以状态类型标识来源，没有独立的技能效果类型。
					info.EffectType = pb.EffectType_EFFECT_TYPE_UNSPECIFIED
				}
			}
			report := b.emit(kind, actorID, applied.ID(), source.skillID, status, amount, before, after, info, nil)
			applied.report = report
			switch {
			case source.status != nil:
				setStatusEvent(report, *source.status)
			case source.phaseID > 0:
				b.reportSkill(report, source.phaseID)
			case source.passive != nil:
				source.passive.record(report)
				for _, id := range source.modifiers {
					source.passive.announce(id)
				}
			}
		},
	}
}

// ApplyDamage 按目标当前生命限制实际伤害，并将结算结果交给战报回调。
func ApplyDamage(context EffectApplyContext, resolution EffectResolution) error {
	return applyHealth(context, resolution, pb.BattleEventType_BATTLE_EVENT_TYPE_DAMAGE)
}

// ApplyHeal 按目标缺失生命限制实际治疗，避免溢出治疗参与后续联动。
func ApplyHeal(context EffectApplyContext, resolution EffectResolution) error {
	return applyHealth(context, resolution, pb.BattleEventType_BATTLE_EVENT_TYPE_HEAL)
}

// applyHealth 统一处理内置伤害和治疗的生命边界，先限制增量再相加以避免整数溢出。
func applyHealth(context EffectApplyContext, resolution EffectResolution, kind pb.BattleEventType) error {
	before := context.Target.HP()
	amount := max(0, resolution.Amount)
	var after int64
	if kind == pb.BattleEventType_BATTLE_EVENT_TYPE_HEAL {
		amount = min(context.Target.MaxHP()-before, amount)
		after = before + amount
	} else {
		amount = min(before, amount)
		after = before - amount
	}
	context.Target.SetHP(after)
	context.Emit(kind, "", amount, before, context.Target.HP(), resolution)
	return nil
}

// effectTarget 只累计当前处理器写入的变化，嵌套效果通过自己的实例独立结算。
type effectTarget struct {
	report  *pb.BattleEvent
	unit    *unit
	hpDelta int64 // 当前效果实际写入的生命变化，扣血为负，回血为正。
}

// ID 返回单位实例编号。
func (t *effectTarget) ID() string { return t.unit.Config.InstanceID }

// HP 返回单位当前生命值。
func (t *effectTarget) HP() int64 { return t.unit.HP }

// MaxHP 返回单位生命上限。
func (t *effectTarget) MaxHP() int64 { return t.unit.Config.MaxHP }

// SetHP 设置单位当前生命值。
func (t *effectTarget) SetHP(value int64) {
	t.hpDelta += value - t.unit.HP
	t.unit.HP = value
}

type shieldState struct {
	attacker *unit
	absorbed int64
}

// applyShield 同名护盾刷新到较大剩余量；保持已吸收数及最后的攻击者。
func (s *Settlement) applyShield(owner, target *unit, id int32, amount, duration int64) {
	if amount <= 0 || !target.alive() {
		return
	}
	barrier := &shieldState{}
	if old := target.aura(id, nil); old != nil {
		amount = max(old.Value, amount)
		barrier = old.shield
	}
	s.battle.putAura(target, &PassiveAura{owner: owner, id: id, AuraInfo: skill.AuraInfo{Value: amount}, shield: barrier}, duration, pb.StatusType_STATUS_TYPE_ATTRIBUTE_MODIFIER, AttributeModifier{})
}

// absorbShields 逐个消耗护盾，记录破盾事件，在本次扣血后再触发反震。
func (s *Settlement) absorbShields(actor, target *unit, amount int64) (int64, []*PassiveAura) {
	var broken []*PassiveAura
	for _, status := range target.Statuses {
		j := status.Config.phase
		if j == nil || j.shield == nil || amount <= 0 {
			continue
		}
		absorb := min(amount, j.Value)
		amount -= absorb
		j.Value -= absorb
		j.shield.attacker = actor
		j.shield.absorbed += absorb
		if j.Value == 0 {
			broken = append(broken, j)
		}
	}
	for _, j := range broken {
		s.battle.removeAura(target, j)
	}
	return amount, broken
}

// onShieldEnd 分别派发护盾被击破和结束时的效果，保留原攻击者与累计吸收量。
func (s *Settlement) onShieldEnd(target *unit, j *PassiveAura, broken bool) {
	event := PhaseContext{Actor: PhaseUnit{j.shield.attacker}, Broken: broken, SourceID: j.id, Amount: j.shield.absorbed}
	s.battle.emitPhase(j.owner, target, skill.EventShieldEnd, event)
}

// beforeDamage 依次结算普攻强化、受击减伤、吸收和暂缓伤害。
func (s *Settlement) beforeDamage(actor, target *unit, res *EffectResolution, hit *strike) []*PassiveAura {
	if res.Amount <= 0 {
		return nil
	}
	if hit != nil {
		if hit.basic && !hit.damaged {
			s.battle.emitPhase(actor, target, skill.EventBeforeBasicDamage, PhaseContext{Stage: skill.PhaseBeforeHit, hit: hit, result: res})
			if j := actor.bonusAura(skill.BasicDamageBonus); j != nil {
				res.Amount = ScalePermille(res.Amount, 1000+j.Value)
			}
		}
		if j := target.bonusAura(skill.DirectDamageReduction); j != nil {
			res.Amount = ScalePermille(res.Amount, 1000-j.Value)
		}
	}
	amount, broken := s.absorbShields(actor, target, res.Amount)
	res.Amount = amount
	if hit != nil && amount > 0 {
		s.battle.emitPhase(target, target, skill.EventBeforeHPLoss, PhaseContext{Actor: PhaseUnit{actor}, Amount: amount, result: res})
	}
	return broken
}

// DeferredDamage 保存一次暂缓扣血的初始值、剩余次数与抵消次数。
// DeferDamage 从本次直接伤害扣除暂缓量，将后续扣血交给状态时间线。
func (c *PhaseContext) DeferDamage(amount, ticks int64) {
	c.result.Amount -= amount
	a := &PassiveAura{owner: c.Owner.u, id: c.ID, AuraInfo: skill.AuraInfo{Value: amount, Wound: &DeferredDamage{Original: amount, Ticks: ticks}}}
	c.battle.putAura(c.Target.u, a, ticks*1000, pb.StatusType_STATUS_TYPE_DOT, AttributeModifier{})
}

// PeriodicDamage 以当前状态实例记录周期扣血，不重复产生直接命中。
func (c *PhaseContext) PeriodicDamage(amount int64) {
	c.battle.dealDamage(c.Owner.u, c.Target.u, c.ID, amount, false, c.status)
}

// strikeDamage 计算格挡后的三成伤害或反击的一点五倍伤害，并限制整数边界。
func strikeDamage(amount int64, blocked, counter bool) int64 {
	if amount <= 0 {
		return amount
	}
	if blocked {
		return max(1, amount/10*3+amount%10*3/10)
	}
	if counter {
		return amount + min(math.MaxInt64-amount, amount/2)
	}
	return amount
}

// DamageModifiers 是角色伤害结算时使用的千分比属性，按同属性或效果 Buff 编号合计。
type DamageModifiers struct {
	Lifesteal int64
	Boss      int64
	BuffBonus map[int32]int64 // 按效果 Buff 编号（如 1001 冰爆、1002 天雷）索引的伤害加成千分比。
}

// Valid 校验属性非负，并保证首领和任一效果 Buff 增伤相加后不会溢出。
func (m DamageModifiers) Valid() bool {
	if m.Lifesteal < 0 || m.Boss < 0 {
		return false
	}
	for _, bonus := range m.BuffBonus {
		if bonus < 0 || bonus > math.MaxInt64-1000-m.Boss {
			return false
		}
	}
	return true
}

// damageAgainst 在护盾吸收前叠加对敌增伤，积攒型自身 Buff 按 buffID 享受对应词条加成。
func (actor *unit) damageAgainst(target *unit, amount int64, buffID int32) int64 {
	if amount <= 0 || actor.Config.Team == target.Config.Team {
		return amount
	}
	m := actor.Config.DamageModifiers
	var bonus int64
	if target.Config.Boss {
		bonus = m.Boss
	}
	if buffID > 0 && m.BuffBonus != nil {
		bonus += m.BuffBonus[buffID]
	}
	if bonus == 0 {
		return amount
	}
	return ScalePermille(amount, 1000+bonus)
}

// damageBase 按攻防差和效果系数计算基础伤害，倍率计算前先令攻防差至少为一。
func damageBase(attack, defense, coefficient int64) int64 {
	return ScalePermille(max(1, attack-defense), coefficient)
}

// addFlat 在比例值上叠加固定数值，防止大额伤害或治疗溢出。
func addFlat(base, flat int64) int64 {
	return base + min(math.MaxInt64-base, flat)
}

// ResolveDamage 共用攻防、浮动和暴击计算，战报类型由各效果包指定。
func (context EffectContext) ResolveDamage(kind pb.EffectType) EffectResolution {
	base := damageBase(context.Actor.Attack, context.Target.Defense, context.Effect.CoefficientPermille)
	amount, critical := context.RollDamage(addFlat(base, context.Effect.Flat))
	return EffectResolution{Kind: kind, Amount: amount, Critical: critical}
}

// RollDamage 对效果算出的伤害依次执行浮动、暴击和保底，保持战斗随机数的消耗顺序。
func (context EffectContext) RollDamage(amount int64) (int64, bool) {
	rules, rng := context.Rules, context.RNG
	if variance := rules.DamageVariancePermille; variance > 0 {
		span := variance*2 + 1
		offset := int64(rng.Uint64()%uint64(span)) - variance
		amount = ScalePermille(amount, 1000+offset)
	}
	critical := rules.CritChancePermille > 0 && rng.Permille() < rules.CritChancePermille
	if critical {
		amount = ScalePermille(amount, rules.CritMultiplierPermille)
	}
	return max(1, amount), critical
}

// baseDamage 计算攻防差的千分比伤害，基础差值及最终伤害保底为一。
func (s *Settlement) baseDamage(actor, target *unit, coefficient int64) int64 {
	return max(1, damageBase(s.battle.unitAttack(actor), s.battle.unitDefense(target), coefficient))
}

// dealAttackDamage 对追加攻击单独判定浮动和暴击。剑影只允许浮动。
func (s *Settlement) dealAttackDamage(actor, target *unit, id int32, coefficient int64, crit bool) {
	if !actor.alive() || !target.alive() {
		return
	}
	ctx := EffectContext{Rules: s.battle.setup.Rules, RNG: s.battle.rng}
	if !crit {
		ctx.Rules.CritChancePermille = 0
	}
	amount, critical := ctx.RollDamage(s.baseDamage(actor, target, coefficient))
	s.dealDamage(actor, target, id, amount, critical, nil)
}

// ResolveHeal 根据攻击、治疗系数和固定值计算未经过受疗修正的治疗量。
func (context EffectContext) ResolveHeal() EffectResolution {
	base := ScalePermille(context.Actor.Attack, context.Effect.CoefficientPermille)
	return EffectResolution{Kind: pb.EffectType_EFFECT_TYPE_HEAL, Amount: max(0, addFlat(base, context.Effect.Flat))}
}

// OnDamage 注册本场伤害结算后的处理函数，按注册顺序同步执行。
func (s *Settlement) OnDamage(handler func(EventContext)) {
	s.onDamage = append(s.onDamage, handler)
}

// OnHeal 注册本场治疗结算后的处理函数，按注册顺序同步执行。
func (s *Settlement) OnHeal(handler func(EventContext)) {
	s.onHeal = append(s.onHeal, handler)
}

// notifyHealth 只按实际生命变化通知监听者，单纯输出战报、无伤命中或满血治疗都不触发。
func (s *Settlement) notifyHealth(actor, target *unit, source effectSource, delta int64, critical bool) {
	if actor == nil || delta == 0 {
		return
	}
	b := s.battle
	ctx := EventContext{
		Source: actor.eventUnit(), Target: target.eventUnit(), SkillID: source.skillID,
		TargetHP: target.HP, TargetMaxHP: target.Config.MaxHP,
	}
	if source.status != nil {
		ctx.StatusID = source.status.Config.ID
	}
	if delta > 0 {
		ctx.Kind, ctx.Amount = skill.EventKindHeal, delta
		for _, handler := range s.onHeal {
			handler(ctx)
		}
		b.SkillSystem.onHealthRestored(actor, target, source, delta)
		return
	}

	ctx.Kind, ctx.Amount, ctx.Critical = skill.EventKindDamaged, -delta, critical
	for _, handler := range s.onDamage {
		handler(ctx)
	}
	b.SkillSystem.onHealthLost(actor, target, critical)
	// 吸血只按对敌实际扣血量回复，治疗派生的连锁伤害不能再次吸血。
	ratio := actor.Config.DamageModifiers.Lifesteal
	if !s.lifestealing && ratio > 0 && actor.Config.Team != target.Config.Team && actor.alive() && actor.HP < actor.Config.MaxHP {
		s.lifestealing = true
		s.heal(actor, actor, 0, ScalePermille(ctx.Amount, ratio), false, nil)
		s.lifestealing = false
	}
}

// healingAmount 合并受疗加成与首个有效的状态修正，避免多来源重复扣减。
func (s *Settlement) healingAmount(target *unit, raw int64) int64 {
	scale := int64(1000)
	if j := target.bonusAura(skill.HealingBonus); j != nil {
		scale += j.Value
	}
	for source, ctx := range target.auraEvents {
		modified := scale
		ctx.Stage, ctx.HealScale = skill.PhaseHealing, &modified
		if s.battle.emitPhase(source, target, skill.EventHealingModifier, ctx) != 0 {
			return ScalePermille(raw, modified)
		}
	}
	return ScalePermille(raw, scale)
}
