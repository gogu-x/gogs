package engine

import (
	"github.com/gogu-x/gogs/battle/battle/internal/skill"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
	"slices"
)

// PhaseUnit 只向触发器和效果提供可比较的战中单位引用，零值表示未选中。
type PhaseUnit struct{ u *unit }

// PhaseContext 只在一次同步结算内有效。联动共享本次计算值，冷却和计数各归持有者。
type PhaseContext struct {
	battle      *Battle
	effect      *phaseEffect
	extraChance int32
	Owner       PhaseUnit    // 当前技能持有者。
	Target      PhaseUnit    // 本次作用对象，联动可以重新选取。
	Actor       PhaseUnit    // 产生事件的单位，如暴击或施法者。
	ID          int32        // 当前处理器对应的技能编号。
	P           []int64      // 已按等级调整的只读参数，顺序对应效果表 ParamKeys。
	Step        *SkillStep   // 正在执行的效果行，核心联动读取其中的系数和状态。
	Event       EventContext // 通用事件和核心联动的事件快照，同步阶段为零值。
	Stage       PassiveStage // 同一被动需要在多个时点执行时区分阶段。
	Applied     bool         // 仅需按结果消耗冷却的处理器写入。

	Amount   int64 // 本次伤害、治疗或等待分支修正的数值。
	Duration int64 // 本次效果或状态的持续毫秒数。

	HP                int64 // 受击后生命快照，不随连锁治疗变化。
	Counter, Blocked  bool
	Broken            bool
	SoloAtEvent       bool
	SourceID          int32 // 当前事件的来源技能编号。
	Hits              []PhaseUnit
	Skill             *SkillConfig
	HealScale         *int64 // 仅受疗修正阶段使用。
	Dispelled, Immune bool
	StatusID          string
	Aura              *PassiveAura

	status *StatusInstance
	hit    *strike
	result *EffectResolution
	report *pb.BattleEvent

	sources []int32        // 当前触发规则允许的来源技能。
	passive *passiveReport // 通用事件响应产生的直接效果战报。
	core    *passiveReport // 核心联动中的充能提示附到来源核心的末条战报。
}

// emitPhase 在结算点同步派发事件，互不关联的订阅使用独立的上下文副本。
func (sys *SkillSystem) emitPhase(owner, target *unit, event EventType, c PhaseContext) int32 {
	c.battle, c.Owner, c.Target = sys.battle, PhaseUnit{owner}, PhaseUnit{target}
	var last int32
	for _, binding := range owner.phases.listeners[event] {
		current := c
		if current.invoke(binding) {
			last = binding.state.id
		}
	}
	return last
}

// accepts 校验来源，并阻止同一结算链递归进入尚未结束的规则。
func (binding *phaseBinding) accepts(source int32) bool {
	return !binding.running && (len(binding.rule.Sources) == 0 || slices.Contains(binding.rule.Sources, source))
}

// Linked 查询当前技能可触发的第一个联动技能，不消耗其触发机会。
func (c *PhaseContext) Linked(event EventType) int32 {
	for _, binding := range c.Owner.u.phases.listeners[event] {
		if binding.accepts(c.ID) {
			return binding.state.id
		}
	}
	return 0
}

// Emit 在父效果的上下文中执行联动，共享本次结算值并恢复父技能身份与参数。
func (c *PhaseContext) Emit(event EventType) int32 {
	parent, id, source, p, step, sources, applied, chance := c.effect, c.ID, c.SourceID, c.P, c.Step, c.sources, c.Applied, c.extraChance
	c.SourceID = id
	var last int32
	for _, binding := range c.Owner.u.phases.listeners[event] {
		if c.invoke(binding) {
			last = binding.state.id
		}
	}
	c.effect, c.ID, c.SourceID, c.P, c.Step, c.sources, c.Applied, c.extraChance = parent, id, source, p, step, sources, applied, chance
	return last
}

// invoke 每条规则只判定一次条件，依次执行效果，在实际生效后提交延迟冷却。
func (c *PhaseContext) invoke(binding *phaseBinding) bool {
	if !binding.accepts(c.SourceID) {
		return false
	}
	binding.running = true
	defer func() { binding.running = false }()
	state, steps := binding.state, binding.rule.Steps
	c.effect, c.ID, c.P, c.Step, c.sources, c.Applied, c.extraChance = state, state.id, nil, nil, binding.rule.Sources, false, 0
	handler := binding.rule.Phase
	if !handler.Match(c) {
		return false
	}
	for i := range steps {
		c.useStep(&steps[i])
		if steps[i].Action != nil {
			c.runAction(&steps[i])
			continue
		}
		steps[i].Handler(c)
	}
	if c.Applied && handler.OnApplied != nil {
		handler.OnApplied(c)
	}
	return true
}

// Alive 判断引用存在且单位仍存活。
func (u PhaseUnit) Alive() bool { return u.u != nil && u.u.alive() }

// HP 读取单位当前生命。
func (u PhaseUnit) HP() int64 { return u.u.HP }

// MaxHP 读取单位最大生命。
func (u PhaseUnit) MaxHP() int64 { return u.u.Config.MaxHP }

// MatchStatus 将状态类型和属性修正交给技能条件，匹配到首个符合项即返回。
func (u PhaseUnit) MatchStatus(match func(pb.StatusType, AttributeModifier) bool) bool {
	for i := range u.u.Statuses {
		cfg := &u.u.Statuses[i].Config
		if match(cfg.Kind, cfg.Modifier) {
			return true
		}
	}
	return false
}

// Ready 检查持有者存活且冷却结束，不消耗机会。
func (c *PhaseContext) Ready() bool { return c.Owner.Alive() && c.Now() >= c.effect.ready }

// Has 判断当前持有者是否携带另一个阶段被动。
func (c *PhaseContext) Has(id int32) bool { return c.Owner.u.phase(id) != nil }

// Extra 按该被动成长概率判定额外目标数。
func (c *PhaseContext) Extra() int64 { return c.battle.extraCount(c.extraChance) }

// Solo 根据存活队友判断当前是否单人作战。
func (c *PhaseContext) Solo() bool { return c.battle.isSolo(c.Owner.u) }

// Now 返回战斗经过的毫秒数。
func (c *PhaseContext) Now() int64 { return c.battle.elapsedMS }

// AttackPower 返回持有者当前攻击力。
func (c *PhaseContext) AttackPower() int64 { return c.battle.unitAttack(c.Owner.u) }

// phaseUnits 按原有目标顺序生成只读引用。
func phaseUnits(units []*unit) []PhaseUnit {
	out := make([]PhaseUnit, len(units))
	for i, u := range units {
		out[i] = PhaseUnit{u}
	}
	return out
}

// allies 按站位选择存活友方，可排除一个单位。
func (c *PhaseContext) allies(exclude PhaseUnit) []PhaseUnit {
	return phaseUnits(c.battle.orderedTargets(c.Owner.u, true, false, exclude.u))
}

// enemies 选择存活敌人，可优先选择低血量目标。
func (c *PhaseContext) enemies(exclude PhaseUnit, low bool) []PhaseUnit {
	return phaseUnits(c.battle.orderedTargets(c.Owner.u, false, low, exclude.u))
}

// lowest 选取生命比例最低的存活友方。
func (c *PhaseContext) lowest(exclude PhaseUnit) PhaseUnit {
	return PhaseUnit{c.battle.lowestAlly(c.Owner.u, exclude.u)}
}

// injured 按生命比例选取限定数量的受伤友方。
func (c *PhaseContext) injured(limit int64) []PhaseUnit {
	return phaseUnits(c.battle.injuredAllies(c.Owner.u, limit))
}

// noticeAs 把参与本次强化的被动附在对应战报上。
func (c *PhaseContext) noticeAs(target PhaseUnit, id int32) {
	c.battle.emitSkillNotice(c.Owner.u, target.u, id)
}

// buffAs 在扩展目标时保持原始状态的来源编号。
func (c *PhaseContext) buffAs(target PhaseUnit, id int32, duration int64, mod AttributeModifier) {
	c.battle.applyBuff(c.Owner.u, target.u, id, duration, mod)
}

// shield 添加护盾并保留同名护盾的吸收记录。
func (c *PhaseContext) shield(target PhaseUnit, amount, duration int64) {
	c.battle.applyShield(c.Owner.u, target.u, c.ID, amount, duration)
}

// attack 按攻防差计算一次可选暴击的追加攻击。
func (c *PhaseContext) attack(target PhaseUnit, coef int64, crit bool) {
	c.battle.dealAttackDamage(c.Owner.u, target.u, c.ID, coef, crit)
}

// base 返回不含随机浮动的攻防差伤害。
func (c *PhaseContext) base(target PhaseUnit, coef int64) int64 {
	return c.battle.baseDamage(c.Owner.u, target.u, coef)
}

// hurt 通过引擎结算固定伤害和护盾。
func (c *PhaseContext) hurt(target PhaseUnit, amount int64) {
	c.battle.dealDamage(c.Owner.u, target.u, c.ID, amount, false, nil)
}

// heal 施加单体治疗并返回实际恢复量，直接治疗可引发联动。
func (c *PhaseContext) heal(target PhaseUnit, amount int64, direct bool) int64 {
	return c.battle.heal(c.Owner.u, target.u, c.ID, amount, direct, nil)
}

// healingAmount 返回受疗修正后的未截断治疗量。
func (c *PhaseContext) healingAmount(target PhaseUnit, raw int64) int64 {
	return c.battle.healingAmount(target.u, raw)
}

// groupHeal 逐个治疗后统一处理本次群疗的联动。
func (c *PhaseContext) groupHeal(targets []PhaseUnit, amount int64) bool {
	var healed []healingResult
	for _, t := range targets {
		if actual := c.heal(t, amount, false); actual > 0 {
			healed = append(healed, healingResult{Target: t.u, Amount: actual})
		}
	}
	c.battle.SkillSystem.onHealingCompleted(c.Owner.u, healed)
	return len(healed) > 0
}

// hot 按秒安排持续治疗。
func (c *PhaseContext) hot(target PhaseUnit, amount, seconds int64) {
	c.applyAura(target, &PassiveAura{AuraInfo: skill.AuraInfo{Value: amount}}, seconds*1000, pb.StatusType_STATUS_TYPE_HOT)
}

// clean 按控制优先级清除一个状态。
func (c *PhaseContext) clean(target PhaseUnit) bool { return c.battle.cleanse(target.u) }

// Config 返回当前效果行的专属参数。
func (c *PhaseContext) Config() *ActionConfig { return c.Step.Config }

// actionTargets 按效果行的目标规则选出作用对象：0 为当前目标，其余沿用 targeting 的选取规则。
func (c *PhaseContext) actionTargets(step *SkillStep) []PhaseUnit {
	if step.TargetRule == 0 {
		if c.Target.Alive() {
			return []PhaseUnit{c.Target}
		}
		return nil
	}
	return phaseUnits(c.battle.targets(c.Owner.u, step.TargetRule))
}

// runAction 对选出的每个目标执行通用效果，执行期间把当前目标切换为作用对象，结束后恢复。
func (c *PhaseContext) runAction(step *SkillStep) {
	origin := c.Target
	for _, target := range c.actionTargets(step) {
		c.Target = target
		step.Action.Apply(c, target)
	}
	c.Target = origin
}

// AdvanceCounter 每次派发只更新一次计数，不受条件组数量和冷却影响。
func (c *PhaseContext) AdvanceCounter(kind CounterType, ok bool) {
	state := c.effect
	switch kind {
	case skill.CounterSameTarget:
		if state.lastTarget != c.Target {
			state.lastTarget = c.Target
			state.count = 0
		}
	case skill.CounterStreak:
		if !ok {
			state.count = 0
		}
	case skill.CounterPerTarget:
		if ok {
			if state.byTarget == nil {
				state.byTarget = make(map[PhaseUnit]int64)
			}
			state.byTarget[c.Target]++
		}
		return
	}
	if ok {
		state.count++
	}
}

// Count 读取本技能累计次数，跨触发时机共享。
func (c *PhaseContext) Count() int64 { return c.effect.count }

// TargetCount 读取当前目标的独立计数。
func (c *PhaseContext) TargetCount() int64 { return c.effect.byTarget[c.Target] }

// Commit 消耗本次触发机会，不影响其他目标的独立计数。
func (c *PhaseContext) Commit() {
	c.effect.ready = c.Deadline(c.effect.cooldown)
	c.effect.count = 0
	delete(c.effect.byTarget, c.Target)
}

// skillMemoryKey 用技能编号和状态类型共同标识一份战中记录。
type skillMemoryKey[T any] int32

// SkillMemory 在指定单位上按需创建战中记录。目标的受保护时间可由不同持有者共享。
func SkillMemory[T any](u PhaseUnit, id int32) *T {
	state := &u.u.phases
	if state.memory == nil {
		state.memory = make(map[any]any)
	}
	key := skillMemoryKey[T](id)
	if value, ok := state.memory[key]; ok {
		return value.(*T)
	}
	value := new(T)
	state.memory[key] = value
	return value
}

// Deadline 按战斗时钟计算截止时间，避免过长的持续时间导致溢出。
func (c *PhaseContext) Deadline(duration int64) int64 {
	return skillReadyAt(c.Now(), duration)
}

// LookupSkillMemory 只读查询已有记录，判断条件时不分配战斗状态。
func LookupSkillMemory[T any](u PhaseUnit, id int32) *T {
	if u.u == nil {
		return nil
	}
	value, _ := u.u.phases.memory[skillMemoryKey[T](id)].(*T)
	return value
}

type skillWindows struct {
	until   int64
	targets map[PhaseUnit]int64
}

// OpenSkillWindow 登记整个技能或单一目标的配合截止时间。
func OpenSkillWindow(c *PhaseContext, duration int64, byTarget bool) {
	w := SkillMemory[skillWindows](c.Owner, c.ID)
	if !byTarget {
		w.until = c.Deadline(duration)
		return
	}
	if w.targets == nil {
		w.targets = make(map[PhaseUnit]int64)
	}
	w.targets[c.Target] = c.Deadline(duration)
}

// WithinSkillWindow 查询窗口是否仍然有效，截止时刻允许触发。
func WithinSkillWindow(c *PhaseContext, byTarget bool) bool {
	w := LookupSkillMemory[skillWindows](c.Owner, c.ID)
	if w == nil {
		return false
	}
	until := w.until
	if byTarget {
		until = w.targets[c.Target]
	}
	return until > 0 && c.Now() <= until
}

// CloseSkillWindow 消耗已经配对的窗口，不影响其他目标。
func CloseSkillWindow(c *PhaseContext, byTarget bool) {
	w := LookupSkillMemory[skillWindows](c.Owner, c.ID)
	if w == nil {
		return
	}
	if byTarget {
		delete(w.targets, c.Target)
	} else {
		w.until = 0
	}
}

type skillProtection struct{ until int64 }

// SkillProtected 查询同一目标上由多名持有者共享的保护期。
func SkillProtected(c *PhaseContext) bool {
	p := LookupSkillMemory[skillProtection](c.Target, c.ID)
	return p != nil && p.until > c.Now()
}

// ProtectSkillTarget 在整组条件通过后登记目标保护期。
func ProtectSkillTarget(c *PhaseContext, duration int64) {
	SkillMemory[skillProtection](c.Target, c.ID).until = c.Deadline(duration)
}

type skillCastRecord struct {
	actor PhaseUnit
	skill string
	until int64
}

// FindCastPartner 按施法顺序寻找不同技能的配对，单人可与自己配对，组队时一方须为持有者。
func FindCastPartner(c *PhaseContext) int {
	pending := LookupSkillMemory[[]skillCastRecord](c.Owner, c.ID)
	if pending == nil || c.Skill == nil {
		return -1
	}
	solo := c.Solo()
	for i, prev := range *pending {
		if prev.until < c.Now() || !prev.actor.Alive() || prev.skill == c.Skill.ID {
			continue
		}
		if solo && prev.actor == c.Owner || !solo && (c.Actor == c.Owner) != (prev.actor == c.Owner) {
			return i
		}
	}
	return -1
}

// RecordSkillCast 配对成功时只消耗一条记录；未配对的出手即使处于冷却也可用于后续配对。
func RecordSkillCast(c *PhaseContext, window int64, matched bool) {
	index := -1
	if matched {
		index = FindCastPartner(c)
	}
	pending := SkillMemory[[]skillCastRecord](c.Owner, c.ID)
	kept := (*pending)[:0]
	for i, prev := range *pending {
		if i == index {
			c.Target = prev.actor
			continue
		}
		if prev.until >= c.Now() && prev.actor.Alive() && (prev.actor != c.Actor || prev.skill != c.Skill.ID) {
			kept = append(kept, prev)
		}
	}
	if index < 0 {
		kept = append(kept, skillCastRecord{c.Actor, c.Skill.ID, c.Deadline(window)})
	}
	*pending = kept
}
