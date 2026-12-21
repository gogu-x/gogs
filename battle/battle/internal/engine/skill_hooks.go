package engine

import (
	"cmp"
	buffspec "github.com/gogu-x/gogs/battle/battle/internal/buff/spec"
	"github.com/gogu-x/gogs/battle/battle/internal/skill"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
	"slices"
)

// onBasicHit 依次派发本人命中、队友命中、追击与普攻结束事件。
func (s *SkillSystem) onBasicHit(owner, target *unit, hit strike) {
	event := PhaseContext{Actor: PhaseUnit{owner}, Counter: hit.counter, Stage: skill.PhaseAfterHit, hit: &hit, Amount: hit.actual}
	s.emitPhase(owner, target, skill.EventBasicHit, event)
	s.emitTeam(owner, target, owner, skill.EventAllyBasicHit, event)
	s.emitPhase(owner, target, skill.EventBasicFollowup, event)
	if !target.alive() || !owner.alive() {
		return
	}
	s.emitFirstStatus(owner, target, skill.EventBasicStatusHit)
	s.emitPhase(owner, target, skill.EventBasicFinish, event)
}

// reservedHits 按预定的顺序收集出手前已生效的附伤，避免由挂载顺序决定伤害结果。
func (u *unit) reservedHits(basic bool) []*PassiveAura {
	var out []*PassiveAura
	for _, status := range u.Statuses {
		a := status.Config.phase
		if a == nil {
			continue
		}
		switch a.bonus {
		case skill.NextBasicFlat, skill.NextBasicAttack:
			if basic {
				out = append(out, a)
			}
		case skill.NextSkillAttack:
			if !basic {
				out = append(out, a)
			}
		}
	}
	slices.SortStableFunc(out, func(a, b *PassiveAura) int { return cmp.Compare(a.priority, b.priority) })
	return out
}

// applyReservedHits 只结算本次出手前已经存在的下一击效果，避免本次回血或破盾立刻消耗附伤。
func (s *SkillSystem) applyReservedHits(actor, target *unit, bonuses []*PassiveAura) {
	for _, a := range bonuses {
		if actor.aura(a.id, nil) == a {
			s.battle.removeAura(actor, a)
		}
		switch a.bonus {
		case skill.NextBasicFlat:
			s.battle.dealDamage(actor, target, a.id, a.Value, false, nil)
		default:
			s.battle.dealAttackDamage(actor, target, a.id, a.Value, true)
		}
	}
}

// RemoveAura 只移除匹配条件时记录的状态实例。
func (c *PhaseContext) RemoveAura() { c.battle.removeAura(c.Target.u, c.Aura) }

// emitTeam 按站位向同阵营中存活的持有者派发同一事件，允许排除事件发起人。
func (s *SkillSystem) emitTeam(team, target, exclude *unit, event EventType, ctx PhaseContext) {
	for _, owner := range s.orderedTargets(team, true, false, exclude) {
		s.emitPhase(owner, target, event, ctx)
	}
}

// emitCastEvents 先派发主动技能命中和有效出手，再按持有者的站位派发施法联动。
func (s *SkillSystem) emitCastEvents(action *battleAction, hits []*unit) {
	owner := action.Actor
	if len(hits) > 0 {
		if !action.Basic {
			s.emitPhase(owner, hits[0], skill.EventActiveHit, PhaseContext{Hits: phaseUnits(hits)})
		}
		s.emitPhase(owner, owner, skill.EventActionHit, PhaseContext{})
	}
	if action.Basic || !owner.alive() {
		return
	}
	cast := PhaseContext{Actor: PhaseUnit{owner}, Skill: &action.Skill}
	s.emitPhase(owner, owner, skill.EventActiveCast, cast)
	s.emitTeam(owner, owner, nil, skill.EventTeamCast, cast)
}

// Longest 从指定单位的主动技能中选剩余冷却最长者，平局沿用携带顺序。
func (c *PhaseContext) Longest(target PhaseUnit, except string) (string, int64) {
	id, ready := "", c.Now()
	for _, skill := range target.u.Config.Skills.Active() {
		if skill.ID != except && target.u.skillReadyMS[skill.ID] > ready {
			id, ready = skill.ID, target.u.skillReadyMS[skill.ID]
		}
	}
	return id, ready
}

// shorten 缩短指定主动技能的冷却，并将新的可用时刻和控制快照写入战报。
func (c *PhaseContext) shorten(target PhaseUnit, skill string, duration int64) {
	b, u := c.battle, target.u
	u.skillReadyMS[skill] = max(b.elapsedMS, u.skillReadyMS[skill]-duration)
	// 沿用历史战报中的冷却标识，与发放被动的养成模块无关。
	report := b.emit(
		pb.BattleEventType_BATTLE_EVENT_TYPE_STATUS_APPLIED, c.Owner.u.Config.InstanceID, u.Config.InstanceID,
		skill, "jade_cooldown", 0, u.HP, u.HP,
		eventInfo{EffectType: pb.EffectType_EFFECT_TYPE_APPLY_STATUS, StatusType: pb.StatusType_STATUS_TYPE_ATTRIBUTE_MODIFIER}, nil,
	)
	report.SkillReadyMs = u.skillReadyMS[skill]
	report.UpdatedControl = b.control(u)
	b.reportSkill(report, c.ID)
}

// chargeState 保存本单位的积攒进度，条件和效果直接引用技能的触发规则。
// chargeBuff 持有单位身上的一个积攒触发型效果 Buff 实例及其满层触发配置。
type chargeBuff struct {
	inst  *buffspec.Instance
	hook  buffspec.ChargeHook
	match func(skill.Context) bool
	step  SkillStep
}

// mountChargeBuff 通过 buff 行为包为单位挂载一个积攒型自身 Buff 实例。
func (u *unit) mountChargeBuff(rule *SkillTrigger, step SkillStep) {
	cfg := &buffspec.Config{
		ID:          step.ID,
		Type:        buffspec.BuffCharge,
		MaxStacks:   rule.Charge.Threshold,
		StackPolicy: buffspec.StackConsumeOnFull,
		Params:      map[buffspec.ParamKey]int64{buffspec.ParamGain: rule.Charge.Gain},
	}
	if rule.Buff != nil {
		copied := *rule.Buff
		copied.MaxStacks = rule.Charge.Threshold
		copied.Params = map[buffspec.ParamKey]int64{buffspec.ParamGain: rule.Charge.Gain}
		cfg = &copied
	}
	behavior := LookupBuff(cfg.Type)
	hook, ok := behavior.(buffspec.ChargeHook)
	if !ok {
		return
	}
	inst, err := buffspec.NewInstance(cfg, behavior)
	if err != nil {
		return
	}
	u.buffs = append(u.buffs, chargeBuff{inst: inst, hook: hook, match: rule.Phase.Match, step: step})
}

// chargeBuffByID 按效果 Buff 编号查找持有者身上的积攒 Buff 实例。
func (c *PhaseContext) chargeBuffByID(buffID int32) *chargeBuff {
	for i := range c.Owner.u.buffs {
		b := &c.Owner.u.buffs[i]
		if b.inst.ID == buffID {
			return b
		}
	}
	return nil
}

// BuffCharge 返回持有者指定效果 Buff 的当前积攒进度与阈值，未携带时均为零。
func (c *PhaseContext) BuffCharge(buffID int32) (current, threshold int64) {
	if b := c.chargeBuffByID(buffID); b != nil {
		return b.hook.Progress(b.inst.State)
	}
	return 0, 0
}

// AddBuffCharge 按效果 Buff 编号补充积攒层数，产生实际增量且处于联动战报上下文时记录提示。
func (c *PhaseContext) AddBuffCharge(buffID int32, gain int64, extraChance int32) {
	if b := c.chargeBuffByID(buffID); b != nil {
		if b.hook.AddExternal(b.inst.State, gain, extraChance, c.battle.extraCount) && c.passive != nil && c.core != nil {
			c.core.announce(c.passive.id)
		}
	}
}

// applyCharges 在全部目标结算后按命中人数推进所有积攒型 Buff 进度，满层且有存活目标时消耗并触发。
func (s *SkillSystem) applyCharges(actor *unit, cfg SkillConfig, attack EventContext) {
	if len(actor.buffs) == 0 || !matchAttackEvent(attack, actor.eventUnit(), skill.RelationSelf) {
		return
	}
	for i := range actor.buffs {
		if !actor.alive() {
			return
		}
		b := &actor.buffs[i]
		if !b.hook.AddHits(b.inst.State, attack.Hits) {
			continue
		}
		rule := b.step.TargetRule
		if rule == pb.TargetRule_TARGET_RULE_UNSPECIFIED {
			rule = pb.TargetRule_TARGET_RULE_ENEMY_ALL
		}
		targets := s.targets(actor, rule)
		if len(targets) == 0 {
			continue
		}
		if b.match != nil {
			owner := PhaseUnit{actor}
			if !b.match(&PhaseContext{battle: s.battle, Owner: owner, Actor: owner, Target: PhaseUnit{targets[0]}, Skill: &cfg, ID: b.step.ID}) {
				continue
			}
		}
		b.hook.Consume(b.inst.State)
		s.triggerCharge(actor, cfg, b.step, targets)
	}
}

// triggerCharge 逐个目标执行积攒 Buff 效果及前置修饰，所有目标结算后才通知搭配联动。
func (s *SkillSystem) triggerCharge(actor *unit, cfg SkillConfig, step SkillStep, targets []*unit) {
	ctx := EventContext{Kind: skill.EventKindPassive, Source: actor.eventUnit(), SkillID: cfg.ID, PassiveID: step.ID}
	core := &passiveReport{id: step.ID}
	if step.ID > 0 {
		ctx.PassiveCount = actor.triggerState().RecordPassive(step.ID, s.battle.elapsedMS)
	}
	if step.Action != nil {
		c := &PhaseContext{battle: s.battle, Owner: PhaseUnit{actor}, Actor: PhaseUnit{actor}, Target: PhaseUnit{targets[0]}, ID: step.ID, Skill: &cfg, Event: ctx, core: core}
		c.useStep(&step)
		c.runAction(&step)
	} else {
		for _, target := range targets {
			if !target.alive() {
				continue
			}
			effect, modifiers := s.modifiedTriggerEffect(actor, target, cfg, *step.Direct, ctx)
			current := step
			current.Direct = &effect
			s.executeSteps(actor, target, cfg, []SkillStep{current}, s.battle.setup.Strategies.Effects, effectSource{buffID: step.ID, passive: core, modifiers: modifiers})
		}
	}
	if step.ID > 0 {
		s.dispatchTrigger(pendingTrigger{context: ctx, skill: cfg, core: core})
		if s.hasPhaseSkills {
			s.onCoreCompleted(actor, step.ID)
		}
	}
}

// onCoreCompleted 依次向触发者、其他友方派发积攒联动，最后通知触发者联动结束。
func (s *SkillSystem) onCoreCompleted(actor *unit, id int32) {
	if !actor.alive() {
		return
	}
	event := PhaseContext{Actor: PhaseUnit{actor}, SourceID: id}
	s.emitPhase(actor, actor, skill.EventCoreTriggered, event)
	s.emitTeam(actor, actor, actor, skill.EventAllyCoreTriggered, event)
	s.emitPhase(actor, actor, skill.EventCoreFinished, event)
}

// onWindupLocked 在锁定目标时就能生成护盾，不依赖玩家是否按下格挡。
func (s *SkillSystem) onWindupLocked(target *unit) {
	s.emitTeam(target, target, nil, skill.EventWindupLocked, PhaseContext{})
}

// onDirectHit 在实际扣血的首段普攻确认强化，并将直接伤害通知目标身上的状态来源。
func (s *SkillSystem) onDirectHit(actor, target *unit, hit *strike, report *pb.BattleEvent, amount int64, critical bool) {
	if amount <= 0 {
		if hit.blocked && !hit.guarded {
			prior := hit.damaged
			hit.confirm(actor, target, report)
			hit.damaged = prior
		}
		return
	}
	hit.critical = hit.critical || critical
	hit.actual += amount
	if hit.basic && !hit.damaged {
		s.emitPhase(actor, target, skill.EventBasicConfirmed, PhaseContext{Stage: skill.PhaseConfirmed, hit: hit, report: report})
		if buff := actor.bonusAura(skill.BasicDamageBonus); buff != nil {
			s.battle.removeAura(actor, buff)
			if report != nil {
				report.TriggeredPassiveIds = append(report.TriggeredPassiveIds, buff.id)
			}
		}
		s.emitPhase(actor, target, skill.EventFirstBasicDamage, PhaseContext{})
	}
	for source, ctx := range target.auraEvents {
		ctx.Stage, ctx.Actor, ctx.Amount, ctx.hit = skill.PhaseRecord, PhaseUnit{actor}, amount, hit
		s.emitPhase(source, target, skill.EventMarkRecord, ctx)
	}
}

// onAfterDamage 每次格挡只派发一次，团队受伤事件共用扣血后的生命快照。
func (s *SkillSystem) onAfterDamage(target *unit, hit *strike, hp, amount int64) {
	if !target.alive() {
		return
	}
	if hit.blocked && !hit.guarded {
		hit.guarded = true
		s.emitTeam(target, target, target, skill.EventAllyBlock, PhaseContext{})
		s.emitPhase(target, target, skill.EventDirectHitTaken, PhaseContext{Blocked: true})
	} else if !hit.blocked && amount > 0 {
		s.emitPhase(target, target, skill.EventDirectHitTaken, PhaseContext{})
	}
	if amount <= 0 {
		return
	}
	event := PhaseContext{HP: hp, Amount: amount}
	s.emitTeam(target, target, nil, skill.EventTeamDamaged, event)
}

// FirstHit 判断本次直接命中是否为本次出手对该目标的首个伤害段。
func (c *PhaseContext) FirstHit() bool { return !c.hit.damaged }

// Critical 返回本次普攻是否已发生暴击。
func (c *PhaseContext) Critical() bool { return c.hit != nil && c.hit.critical }

// Forced 返回本次命中是否使用了必暴机会。
func (c *PhaseContext) Forced() bool { return c.hit != nil && c.hit.forced }

// ForceCritical 将尚未暴击的伤害按战斗规则修正，实际命中后才消耗机会。
func (c *PhaseContext) ForceCritical() {
	if !c.result.Critical {
		c.result.Amount = max(1, ScalePermille(c.result.Amount, c.battle.setup.Rules.CritMultiplierPermille))
	}
	c.hit.forced = true
	c.result.Critical = true
}

// ConfirmHit 在当前命中报告上标注已消耗的被动。
func (c *PhaseContext) ConfirmHit() {
	if c.report != nil {
		c.report.TriggeredPassiveIds = append(c.report.TriggeredPassiveIds, c.ID)
	}
}

type healingResult struct {
	Target *unit
	Amount int64
}

// onHealthChange 按本次结算的血量快照依次派发伤害、暴击、死亡，治疗只派发一次。
func (sys *SkillSystem) onHealthChange(ctx EventContext) {
	cfg := SkillConfig{ID: ctx.SkillID}
	sys.dispatch(ctx, cfg)
	if ctx.Kind != skill.EventKindDamaged {
		return
	}
	if ctx.Critical {
		ctx.Kind = skill.EventKindCritical
		sys.dispatch(ctx, cfg)
	}
	if ctx.TargetHP == 0 {
		ctx.Kind = skill.EventKindDeath
		sys.dispatch(ctx, cfg)
	}
}

// onHealthRestored 先派发所有回血共用的事件，再按直接治疗的来源处理暂缓和群疗联动。
func (sys *SkillSystem) onHealthRestored(actor, target *unit, source effectSource, amount int64) {
	if !sys.hasPhaseSkills {
		return
	}
	sys.emitTeam(target, target, nil, skill.EventTeamHealed, PhaseContext{SoloAtEvent: sys.isSolo(target)})
	if source.status != nil {
		return
	}
	sys.emitFirstStatus(target, target, skill.EventDirectHealReceived)
	if source.directHeal {
		sys.directHeal(actor, target, amount, source.hit)
	}
}

// onHealthLost 监听者执行后按当前存活状态处理死亡印记和友方暴击联动。
func (sys *SkillSystem) onHealthLost(actor, target *unit, critical bool) {
	if !sys.hasPhaseSkills {
		return
	}
	if !target.alive() {
		sys.battle.onUnitDeath(target)
	}
	if critical && actor.alive() {
		sys.emitTeam(actor, actor, nil, skill.EventTeamCritical, PhaseContext{Actor: PhaseUnit{actor}, SoloAtEvent: sys.isSolo(actor)})
	}
}

// onHealingCompleted 对选中的受疗目标依次派发普通联动与首选联动。
func (s *SkillSystem) onHealingCompleted(owner *unit, healed []healingResult) {
	if len(healed) == 0 {
		return
	}
	amounts := make([]int64, len(healed))
	for i, h := range healed {
		amounts[i] = h.Amount
	}
	order := activeBehaviors.OrderHealing(amounts, func(i, j int) bool { return unitLess(healed[i].Target, healed[j].Target) })
	first := true
	for _, idx := range order {
		h := healed[idx]
		if !h.Target.alive() || h.Target.Config.Team != owner.Config.Team {
			continue
		}
		event := PhaseContext{Amount: h.Amount}
		s.emitPhase(owner, h.Target, skill.EventDirectHeal, event)
		if first && s.emitPhase(owner, h.Target, skill.EventFirstDirectHeal, event) != 0 {
			first = false
		}
	}
}

// directHeal 原技能按整次出手汇总群疗，独立治疗当次派发。
func (s *SkillSystem) directHeal(owner, target *unit, amount int64, hit *strike) {
	healed := healingResult{Target: target, Amount: amount}
	if hit != nil && hit.heals != nil {
		*hit.heals = append(*hit.heals, healed)
		return
	}
	s.onHealingCompleted(owner, []healingResult{healed})
}
