package engine

import (
	"cmp"
	"github.com/gogu-x/gogs/battle/battle/internal/skill"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
	"math"
	"slices"
	"sort"
)

// SkillSystem 持有本场技能订阅和待处理的联动，单位独有的冷却、计数和状态保存在 unitSkills。
type SkillSystem struct {
	battle         *Battle
	hasPhaseSkills bool
	listeners      map[EventKind][]skillListener
	pending        []pendingTrigger
}

// onFirstHit 只在第一名实际受伤的目标上消耗出手前保留的附伤，再派发普攻命中。
func (sys *SkillSystem) onFirstHit(actor, target *unit, hit *strike, bonuses []*PassiveAura) {
	if !sys.hasPhaseSkills || !actor.alive() {
		return
	}
	sys.applyReservedHits(actor, target, bonuses)
	if hit.basic && actor.alive() {
		sys.onBasicHit(actor, target, *hit)
	}
}

// onActionCompleted 依次处理群疗、出手后联动、有效攻击事件和按命中人数积攒的效果。
func (sys *SkillSystem) onActionCompleted(action *battleAction, hits []*unit, healed []healingResult) {
	actor := action.Actor
	if sys.hasPhaseSkills && actor.alive() {
		sys.onHealingCompleted(actor, healed)
		sys.emitCastEvents(action, hits)
	}
	if len(hits) == 0 {
		return
	}
	attack := EventContext{Kind: skill.EventKindAttack, Source: actor.eventUnit(), SkillID: action.Skill.ID, Hits: len(hits)}
	sys.dispatch(attack, action.Skill)
	if actor.alive() {
		sys.applyCharges(actor, action.Skill, attack)
	}
}

type unitSkills struct {
	skillReadyMS map[string]int64
	triggers     TriggerState
	cores        []chargeState
	modifiers    []*SkillTrigger
	reactions    []*SkillTrigger
	phases       phaseState
}

type phaseEffect struct {
	id         int32
	cooldown   int64
	ready      int64
	count      int64
	lastTarget PhaseUnit
	byTarget   map[PhaseUnit]int64
}

// phaseBinding 绑定一条规则与持有者的独立状态。同技能不同触发时机共用计数和冷却。
type phaseBinding struct {
	rule    *SkillTrigger
	state   *phaseEffect
	running bool
}

// phaseState 保存同步触发的绑定和各技能自行管理的战中数据。
type phaseState struct {
	listeners map[EventType][]*phaseBinding
	effects   map[int32]*phaseEffect
	memory    map[any]any
}

// initSkillTriggers 按优先级和携带顺序构建单位的战中索引，增援不清空已有队友的状态。
// 规则按时机分流：积攒、核心伤害前修饰、通用事件和同步阶段，各路径共用同一种效果处理器。
func (u *unit) initSkillTriggers() {
	for _, rule := range u.Config.orderedTriggers() {
		step := rule.Steps[0]
		switch {
		case rule.Charge != nil:
			u.cores = append(u.cores, chargeState{rule: rule.Charge, step: step, match: rule.Phase.Match})
		case rule.Event == skill.EventBeforeCoreDamage:
			u.modifiers = append(u.modifiers, rule)
		case rule.Condition != nil && rule.Condition.EventKind() != 0:
			u.reactions = append(u.reactions, rule)
		default:
			if u.phases.effects == nil {
				u.phases.effects = make(map[int32]*phaseEffect)
				u.phases.listeners = make(map[EventType][]*phaseBinding)
			}
			state := u.phases.effects[step.ID]
			if state == nil {
				state = &phaseEffect{id: step.ID, cooldown: rule.Phase.CooldownMS}
				u.phases.effects[step.ID] = state
			}
			u.phases.listeners[rule.Event] = append(u.phases.listeners[rule.Event], &phaseBinding{rule: rule, state: state})
		}
	}
}

// orderedTriggers 在入场时汇总各技能的订阅，同优先级保留装备顺序。
func (cfg *UnitConfig) orderedTriggers() []*SkillTrigger {
	var rules []*SkillTrigger
	for _, s := range cfg.Skills.Triggered() {
		for i := range s.Triggers {
			rules = append(rules, &s.Triggers[i])
		}
	}
	slices.SortStableFunc(rules, func(a, b *SkillTrigger) int { return cmp.Compare(a.Priority, b.Priority) })
	return rules
}

// extraCount 按本场随机序列判定是否额外增加一份，一级没有额外概率且不消耗随机数。
func (sys *SkillSystem) extraCount(permille int32) int64 {
	if permille > 0 && chanceMatch(permille, sys.battle.rng) {
		return 1
	}
	return 0
}

// phase 返回已携带效果的战中数据，未携带时为 nil。
func (u *unit) phase(id int32) *phaseEffect { return u.phases.effects[id] }

// skillReadyAt 计算冷却到期的战斗时刻，避免极长冷却溢出后提前可用。
func skillReadyAt(startMS, cooldownMS int64) int64 {
	return startMS + min(cooldownMS, math.MaxInt64-startMS)
}

// initSkillCooldowns 只给新增技能设置入场冷却，同编号技能保留原来的到期时刻。
func (u *unit) initSkillCooldowns() {
	active := u.Config.Skills.Active()
	if len(active) > 0 && u.skillReadyMS == nil {
		u.skillReadyMS = make(map[string]int64, len(active))
	}
	for _, skill := range active {
		if _, known := u.skillReadyMS[skill.ID]; !known {
			u.skillReadyMS[skill.ID] = skillReadyAt(u.enteredMS, skill.InitialCooldownMS)
		}
	}
}

// canCastActive 按当前战斗时间和状态限制判断技能是否可用，到期当毫秒即可释放。
func (sys *SkillSystem) canCastActive(actor *unit, id string) bool {
	if sys.battle.elapsedMS < actor.skillReadyMS[id] {
		return false
	}
	restrictions := sys.battle.restrictions(actor)
	// 眩晕期间由普攻按原节奏结算跳过，不能反复提交无消耗的主动技来清除回合状态。
	return !restrictions.BlockActiveSkill && (actor.Config.Team != pb.BattleTeam_BATTLE_TEAM_ATTACKER || !restrictions.SkipAction)
}

// command 只查找允许通过操作指令释放的技能，事件技能始终不能手动释放。
func (sys *SkillSystem) command(actor *unit, id string) *SkillConfig {
	if basic := actor.Config.Skills.Basic(); basic.ID == id {
		return basic
	}
	active := actor.Config.Skills.Active()
	for i := range active {
		if active[i].ID == id && sys.canCastActive(actor, id) {
			return &active[i]
		}
	}
	return nil
}

// commandMatches 在消耗行动或冷却前按首个选定目标检查出手条件。
func (sys *SkillSystem) commandMatches(actor, target *unit, cfg *SkillConfig) bool {
	match := cfg.Triggers[0].Phase.Match
	if match == nil {
		return true
	}
	owner := PhaseUnit{actor}
	return match(&PhaseContext{battle: sys.battle, Actor: owner, Owner: owner, Target: PhaseUnit{target}, Skill: cfg, ID: cfg.ConfigID})
}

// availableCommand 让机器人预览与实际出手共用条件。单体指令可显式指定任一合法敌人。
func (sys *SkillSystem) availableCommand(actor *unit, cfg *SkillConfig) bool {
	if cfg.Triggers[0].Phase.Match == nil {
		return true
	}
	if cfg.TargetRule == pb.TargetRule_TARGET_RULE_ENEMY_SINGLE {
		for _, candidate := range sys.battle.units {
			if candidate.alive() && candidate.Config.Team != actor.Config.Team && sys.commandMatches(actor, candidate, cfg) {
				return true
			}
		}
		return false
	}
	targets := sys.commandTargets(actor, cfg.TargetRule, "")
	return len(targets) > 0 && sys.commandMatches(actor, targets[0], cfg)
}

// AvailableSkills 为机器人创建独立技能快照，实际施法仍由 ApplyInput 再次校验。
func (sys *SkillSystem) AvailableSkills(id string) map[string]pb.TargetRule {
	actor := sys.battle.byID[id]
	if actor == nil || !actor.alive() {
		return nil
	}
	basic := actor.Config.Skills.Basic()
	skills := make(map[string]pb.TargetRule)
	if sys.availableCommand(actor, basic) {
		skills[basic.ID] = basic.TargetRule
	}
	for _, skill := range actor.Config.Skills.Active() {
		if sys.canCastActive(actor, skill.ID) && sys.availableCommand(actor, &skill) {
			skills[skill.ID] = skill.TargetRule
		}
	}
	return skills
}

// startCooldown 记录主动技能再次可用的时刻，玩家零冷却技能按自身出手间隔限速。
func (sys *SkillSystem) startCooldown(action *battleAction) int64 {
	if action.Basic {
		return 0
	}
	cooldown := action.Skill.CooldownMS
	if cooldown == 0 && action.Actor.Config.Team == pb.BattleTeam_BATTLE_TEAM_ATTACKER {
		cooldown = sys.battle.attackInterval(action.Actor)
	}
	if cooldown == 0 {
		return 0
	}
	ready := skillReadyAt(sys.battle.elapsedMS, cooldown)
	action.Actor.skillReadyMS[action.Skill.ID] = ready
	return ready
}

// skillListener 在单位入场时按事件、入场顺序和被动携带顺序绑定。
type skillListener struct {
	owner *unit
	cfg   *SkillTrigger
}

// eventUnit 提取事件判定所需的身份和阵营，避免向处理器暴露可变单位。
func (u *unit) eventUnit() EventUnit {
	return EventUnit{ID: u.Config.InstanceID, Team: u.Config.Team}
}

// StartSkills 在所有初始成员和状态就绪后启动一次监听，避免队员漏掉初始事件。
func (sys *SkillSystem) StartSkills() {
	if sys.listeners != nil {
		return
	}
	sys.listeners = make(map[EventKind][]skillListener)
	sys.battle.OnDamage(sys.onHealthChange)
	sys.battle.OnHeal(sys.onHealthChange)
	for _, actor := range sys.battle.units {
		sys.bindSkills(actor)
	}
	for _, actor := range sys.battle.units {
		sys.notifyInitialStatuses(actor)
	}
	sys.battle.checkInputEnd()
}

// bindSkills 只订阅结算后的效果，伤害前修饰仍按当前目标单独判定。
func (sys *SkillSystem) bindSkills(owner *unit) {
	for _, rule := range owner.reactions {
		kind := rule.Condition.EventKind()
		sys.listeners[kind] = append(sys.listeners[kind], skillListener{owner: owner, cfg: rule})
	}
}

// matches 将一次事件的所有条件组一起交给触发器，共用本次计数和冷却。
func (sys *SkillSystem) matches(owner *unit, rule *SkillTrigger, ctx EventContext) bool {
	return owner.triggerState().Match(rule.ID, rule.Condition, ctx, owner.eventUnit(), sys.battle.elapsedMS, sys.battle.rng)
}

// pendingTrigger 同时保留触发事件快照和本次原技能，避免联动效果丢失原技能参数。
type pendingTrigger struct {
	context EventContext
	skill   SkillConfig
	core    *passiveReport
}

// dispatch 派发攻击、生命变化或状态事件。
func (sys *SkillSystem) dispatch(ctx EventContext, skill SkillConfig) {
	sys.dispatchTrigger(pendingTrigger{context: ctx, skill: skill})
}

// dispatchTrigger 按事件发生顺序处理联动。同一条派生链上，每个单位的同一触发规则最多响应一次。
func (sys *SkillSystem) dispatchTrigger(trigger pendingTrigger) {
	if len(sys.listeners[trigger.context.Kind]) == 0 {
		return
	}
	sys.pending = append(sys.pending, trigger)
	if len(sys.pending) > 1 {
		return
	}
	fired := make(map[skillListener]bool)
	for i := 0; i < len(sys.pending); i++ {
		current := sys.pending[i].context
		for _, listener := range sys.listeners[current.Kind] {
			owner, cfg := listener.owner, listener.cfg
			if !owner.alive() && !matchDeathEvent(current, owner.eventUnit(), skill.RelationSelf) {
				continue
			}
			if fired[listener] || !sys.matches(owner, cfg, current) {
				continue
			}
			fired[listener] = true
			pending := sys.pending[i]
			c := sys.eventContext(owner, cfg, pending.skill, current, &passiveReport{id: cfg.Steps[0].ID}, pending.core)
			for j := range cfg.Steps {
				c.useStep(&cfg.Steps[j])
				cfg.Steps[j].Handler(c)
			}
		}
	}
	clear(sys.pending)
	sys.pending = sys.pending[:0]
}

// notifyStatus 在状态已写入、刷新和速度同步完成后发布事件。
func (sys *SkillSystem) notifyStatus(source, target *unit, skillID, statusID string) {
	if sys.hasPhaseSkills && sys.listeners != nil {
		sys.emitPhase(target, target, skill.EventStatusApplied, PhaseContext{StatusID: statusID})
	}
	sys.dispatch(EventContext{
		Kind: skill.EventKindStatusApplied, Source: source.eventUnit(), Target: target.eventUnit(),
		SkillID: skillID, StatusID: statusID,
	}, SkillConfig{ID: skillID})
}

// notifyInitialStatuses 确保初始状态只在开战或增援成功后触发，避免访问尚未入场的单位。
func (sys *SkillSystem) notifyInitialStatuses(actor *unit) {
	for _, status := range actor.Config.InitialStatus {
		sys.notifyStatus(actor, actor, "", status.ID)
	}
}

// modifiedTriggerEffect 逐目标判断前置强化条件，不改动原始配置或重复累计核心次数。
func (sys *SkillSystem) modifiedTriggerEffect(actor, target *unit, skill SkillConfig, effect EffectConfig, ctx EventContext) (EffectConfig, []int32) {
	if ctx.PassiveID <= 0 || len(actor.modifiers) == 0 {
		return effect, nil
	}
	ctx.Target = target.eventUnit()
	if len(target.Statuses) > 0 {
		ctx.TargetStatuses = make([]EventStatus, len(target.Statuses))
		for i := range target.Statuses {
			state := &target.Statuses[i].Config
			ctx.TargetStatuses[i] = EventStatus{Kind: state.Kind, SpeedFlat: state.Modifier.SpeedFlat}
		}
	}
	var modifiers []int32
	for _, rule := range actor.modifiers {
		if !sys.matches(actor, rule, ctx) {
			continue
		}
		for i := range rule.Steps {
			step := &rule.Steps[i]
			// 修饰处理器在 Amount 上累加核心伤害系数，差值即本次强化量。
			c := sys.eventContext(actor, rule, skill, ctx, nil, nil)
			c.Target, c.Amount = PhaseUnit{target}, effect.CoefficientPermille
			c.useStep(step)
			step.Handler(c)
			if bonus := c.Amount - effect.CoefficientPermille; bonus != 0 {
				effect.CoefficientPermille = c.Amount
				modifiers = append(modifiers, step.ID)
			}
		}
	}
	return effect, modifiers
}

// eventContext 为通用事件和核心修饰构造处理器上下文，持有者即被动拥有者。
func (sys *SkillSystem) eventContext(owner *unit, rule *SkillTrigger, skill SkillConfig, ctx EventContext, report, core *passiveReport) *PhaseContext {
	self := PhaseUnit{owner}
	var sources []int32
	if rule.Condition != nil {
		sources = rule.Condition.SourceIDs()
	}
	return &PhaseContext{battle: sys.battle, Owner: self, Actor: self, Target: self, Skill: &skill, Event: ctx,
		SourceID: ctx.PassiveID, sources: sources, passive: report, core: core}
}

// useStep 切换到当前执行的效果行，参数、额外概率和技能编号随之更新。
func (c *PhaseContext) useStep(step *SkillStep) {
	c.Step, c.P, c.extraChance = step, step.Params, step.ExtraChancePermille
	if c.effect == nil {
		c.ID = step.ID
	}
}

// Sources 返回当前触发规则允许的来源技能。
func (c *PhaseContext) Sources() []int32 { return c.sources }

// modifiedTriggerEffect 逐目标判断前置强化条件，不改动原始配置或重复累计核心次数。
func (c *PhaseContext) ApplyDamage(handler EffectResolver) {
	if c.Step == nil || c.Step.DamageCoefficientPermille <= 0 {
		return
	}
	kind := c.Step.ReportType
	if kind == pb.EffectType_EFFECT_TYPE_UNSPECIFIED {
		kind = pb.EffectType_EFFECT_TYPE_DAMAGE
	}
	c.ApplyWith(c.Step.TargetRule, EffectConfig{Kind: kind, CoefficientPermille: c.Step.DamageCoefficientPermille}, handler)
}

// ApplyStatus 按状态目标规则派发当前效果行已编译的状态。
func (c *PhaseContext) ApplyStatus() {
	if c.Step != nil && c.Step.Status != nil {
		status := c.Step.Status
		c.Apply(c.Step.StatusTargetRule, EffectConfig{Kind: pb.EffectType_EFFECT_TYPE_APPLY_STATUS, StatusID: status.ID, Status: status})
	}
}

// Apply 通过已注册的效果处理器执行治疗、状态等追加效果。
func (c *PhaseContext) Apply(rule pb.TargetRule, effect EffectConfig) {
	c.ApplyWith(rule, effect, c.battle.setup.Strategies.Effects)
}

// ApplyWith 逐目标调用同一处理器计算并应用追加效果，不再累计命中次数。
func (c *PhaseContext) ApplyWith(rule pb.TargetRule, effect EffectConfig, handler EffectResolver) {
	b := c.battle
	var skill SkillConfig
	if c.Skill != nil {
		skill = *c.Skill
	}
	step := SkillStep{ID: c.ID, Direct: &effect}
	if c.passive != nil {
		step.ID = c.passive.id
	}
	if c.Step != nil {
		step.EffectID = c.Step.EffectID
	}
	steps := []SkillStep{step}
	for _, target := range b.targets(c.Owner.u, rule) {
		b.executeSteps(c.Owner.u, target, skill, steps, handler, effectSource{passive: c.passive})
	}
}

// targets 按技能目标规则选取目标单位。
func (sys *SkillSystem) targets(actor *unit, rule pb.TargetRule) []*unit {
	views := make([]UnitView, 0, len(sys.battle.units))
	for _, candidate := range sys.battle.units {
		views = append(views, sys.battle.unitView(candidate))
	}
	ids := sys.battle.setup.Strategies.Targets.Select(TargetQuery{Actor: sys.battle.unitView(actor), Units: views, Rule: rule})
	selected := make([]*unit, 0, len(ids))
	for _, id := range ids {
		if candidate := sys.battle.byID[id]; candidate != nil && candidate.alive() {
			selected = append(selected, candidate)
		}
	}
	return selected
}

// targetIDs 提取目标单位的编号。
func targetIDs(targets []*unit) []string {
	ids := make([]string, 0, len(targets))
	for _, target := range targets {
		ids = append(ids, target.Config.InstanceID)
	}
	return ids
}

// firstTarget 取出首个目标供动作事件使用。
func firstTarget(ids []string) string {
	if len(ids) == 0 {
		return ""
	}
	return ids[0]
}

// commandTargets 验证显式选定的目标，未指定时按技能规则选取。
func (sys *SkillSystem) commandTargets(actor *unit, rule pb.TargetRule, id string) []*unit {
	if id != "" && rule == pb.TargetRule_TARGET_RULE_ENEMY_SINGLE {
		target := sys.battle.byID[id]
		if target == nil || target.Config.Team == actor.Config.Team || !target.alive() {
			return nil
		}
		return []*unit{target}
	}
	selected := sys.targets(actor, rule)
	if id != "" && (len(selected) != 1 || selected[0].Config.InstanceID != id) {
		return nil
	}
	return selected
}

// orderedTargets 按存活、阵营、血量和站位取稳定顺序，攻防双方均可使用。
func (sys *SkillSystem) orderedTargets(owner *unit, allies, low bool, exclude *unit) []*unit {
	var out []*unit
	for _, u := range sys.battle.units {
		if u.alive() && (owner.Config.Team == u.Config.Team) == allies && u != exclude {
			out = append(out, u)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, z := out[i], out[j]
		if low {
			if d := CompareRatio(a.HP, a.Config.MaxHP, z.HP, z.Config.MaxHP); d != 0 {
				return d < 0
			}
		}
		return unitLess(a, z)
	})
	return out
}

// lowestAlly 按血量比例选友方，明确排除已受疗者等不可选目标。
func (sys *SkillSystem) lowestAlly(owner, exclude *unit) *unit {
	group := sys.orderedTargets(owner, true, true, exclude)
	if len(group) == 0 {
		return nil
	}
	return group[0]
}

// isSolo 每次判断当前是否还有其他存活队友。
func (sys *SkillSystem) isSolo(owner *unit) bool {
	for _, u := range sys.battle.units {
		if u != owner && u.alive() && u.Config.Team == owner.Config.Team {
			return false
		}
	}
	return true
}

// injuredAllies 选不超过上限的受伤友方。
func (s *SkillSystem) injuredAllies(owner *unit, limit int64) []*unit {
	var out []*unit
	for _, u := range s.orderedTargets(owner, true, true, nil) {
		if u.HP >= u.Config.MaxHP || int64(len(out)) >= limit {
			break
		}
		out = append(out, u)
	}
	return out
}
