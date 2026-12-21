package engine

import (
	"fmt"
	"github.com/gogu-x/gogs/battle/battle/internal/skill"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
	"math"
	"slices"
	"strconv"
)

// StatusSystem 管理状态施加、刷新、移除及周期触发。实例编号在整场战斗中唯一。
type StatusSystem struct {
	battle     *Battle
	nextStatus uint64
}

// Validate 检查持续时间与周期配置，避免同时使用两种计时方式。
func (s StatusConfig) Validate() error {
	if s.DurationMS < 0 || s.IntervalMS < 0 || s.DurationTurns < 0 {
		return fmt.Errorf("状态 %s 的持续时间和间隔不能为负数", s.ID)
	}
	if s.DurationMS == 0 {
		if s.DurationTurns == 0 || s.IntervalMS != 0 {
			return fmt.Errorf("状态 %s 的回合模式需要正数回合且不能配置毫秒间隔", s.ID)
		}
		return nil
	}
	if s.DurationTurns != 0 {
		return fmt.Errorf("状态 %s 不能同时配置持续回合和毫秒数", s.ID)
	}
	periodic := s.Kind == pb.StatusType_STATUS_TYPE_DOT || s.Kind == pb.StatusType_STATUS_TYPE_HOT
	if periodic && s.IntervalMS == 0 {
		return fmt.Errorf("限时持续伤害或治疗状态 %s 需要配置生效间隔", s.ID)
	}
	if !periodic && s.IntervalMS != 0 {
		return fmt.Errorf("非周期状态 %s 不能配置生效间隔", s.ID)
	}
	return nil
}

// IsActive 判断状态是否仍在生效，限时状态由时间轴负责移除。
func (s StatusInstance) IsActive() bool {
	return s.Config.DurationMS > 0 || s.Remaining > 0
}

// unitModifier 汇总目标当前生效状态的属性修正。
func (s *StatusSystem) unitModifier(actor *unit) AttributeModifier {
	return s.battle.setup.Strategies.Statuses.Modifier(actor.Statuses)
}

// hasStatus 检查单位身上是否有指定类型的生效状态。
func (s *StatusSystem) hasStatus(actor *unit, kind pb.StatusType) bool {
	return s.battle.setup.Strategies.Statuses.Has(actor.Statuses, kind)
}

// restrictions 返回状态对出手、架势和主动技能的限制。
func (s *StatusSystem) restrictions(actor *unit) ActionRestrictions {
	return s.battle.setup.Strategies.Statuses.Restrictions(actor.Statuses)
}

// statusIndex 定位本场唯一状态实例。
func (u *unit) statusIndex(id uint64) int {
	for index := range u.Statuses {
		if u.Statuses[index].InstanceID == id {
			return index
		}
	}
	return -1
}

// refreshIndex 查找可续期的同名限时状态，独立来源分别计时。
func (u *unit) refreshIndex(next StatusInstance) int {
	for i, prev := range u.Statuses {
		if prev.Config.DurationMS > 0 && prev.Config.ID == next.Config.ID &&
			(prev.SourceID == next.SourceID || sharedAura(prev, next)) {
			return i
		}
	}
	return -1
}

// applyStatus 施加初始状态或战中授予的状态。
func (s *StatusSystem) applyStatus(source, target *unit, skillID string, config StatusConfig) error {
	return s.applyStatusFrom(source, target, skillID, config, nil)
}

// applyStatusFrom 为新增或刷新状态统一记录来源、同步行动时间并派发施加事件。
func (s *StatusSystem) applyStatusFrom(source, target *unit, skillID string, config StatusConfig, passive *passiveReport) error {
	if err := config.Validate(); err != nil {
		return err
	}
	b := s.battle
	if b.hasPhaseSkills && isControl(config.Kind) && target.bonusAura(skill.ControlImmunity) != nil {
		return nil
	}
	instance := StatusInstance{
		Config: config, Remaining: config.DurationTurns, SourceID: source.Config.InstanceID,
		SkillID: skillID, Version: 1,
	}
	if passive != nil {
		instance.PassiveID = passive.id
	}
	if config.DurationMS > 0 {
		if b.elapsedMS > math.MaxInt64-config.DurationMS {
			return fmt.Errorf("状态 %s 到期毫秒时间溢出", config.ID)
		}
		instance.ExpireMs = b.elapsedMS + config.DurationMS
	}
	old := b.attackInterval(target)
	report, err := s.installStatus(target, instance, passive)
	if err != nil {
		return err
	}
	s.syncStatusSpeed(target, old, report)
	b.notifyStatus(source, target, skillID, config.ID)
	return nil
}

// installStatus 续期时保留实例编号并使旧任务失效，新实例沿用状态策略给出的配置和剩余回合。
func (s *StatusSystem) installStatus(target *unit, instance StatusInstance, passive *passiveReport) (*pb.BattleEvent, error) {
	if instance.Config.DurationMS > 0 {
		if index := target.refreshIndex(instance); index >= 0 {
			prev := target.Statuses[index]
			instance.InstanceID = prev.InstanceID
			instance.Version = prev.Version + 1
			return s.activateStatus(target, index, instance, passive), nil
		}
	}
	statuses, err := s.battle.setup.Strategies.Statuses.Apply(target.Statuses, instance.Config)
	if err != nil {
		return nil, err
	}
	target.Statuses = statuses
	var report *pb.BattleEvent
	for index, status := range statuses {
		if status.InstanceID != 0 {
			continue
		}
		s.nextStatus++
		instance.InstanceID = s.nextStatus
		instance.Config, instance.Remaining = status.Config, status.Remaining
		report = s.activateStatus(target, index, instance, passive)
	}
	return report, nil
}

// activateStatus 写入已分配编号的状态，并安排本版本的到期与周期任务。
func (s *StatusSystem) activateStatus(target *unit, index int, instance StatusInstance, passive *passiveReport) *pb.BattleEvent {
	target.Statuses[index] = instance
	s.scheduleStatus(target, instance)
	return s.battle.reportStatusApplied(target, instance, passive)
}

// scheduleStatus 安排到期和首次周期任务，刷新版本使历史任务自动失效。
func (s *StatusSystem) scheduleStatus(target *unit, status StatusInstance) {
	if status.Config.DurationMS == 0 {
		return
	}
	s.battle.schedule(&timelineItem{
		ElapsedMs: status.ExpireMs, Phase: phaseStatusExpire, Actor: target,
		StatusID: status.InstanceID, StatusVersion: status.Version,
	})
	s.scheduleStatusTick(target, status)
}

// scheduleStatusTick 只安排严格早于到期时刻的周期任务。被动按秒计数的最后一跳由到期任务处理。
func (s *StatusSystem) scheduleStatusTick(target *unit, status StatusInstance) {
	interval := status.Config.IntervalMS
	if interval <= 0 {
		return
	}
	now := s.battle.elapsedMS
	if aura := status.Config.phase; aura != nil {
		if aura.Next <= now {
			aura.Next = now + interval
		}
		interval = aura.Next - now
	}
	if interval >= status.ExpireMs-now {
		return
	}
	s.battle.schedule(&timelineItem{
		ElapsedMs: now + interval, Phase: phaseStatusTick, Actor: target,
		StatusID: status.InstanceID, StatusVersion: status.Version,
	})
}

// handleStatusTask 以实例编号和版本匹配任务，旧状态留下的任务不再结算。
func (s *StatusSystem) handleStatusTask(item *timelineItem) {
	target := item.Actor
	index := target.statusIndex(item.StatusID)
	if index < 0 || target.Statuses[index].Version != item.StatusVersion {
		return
	}
	status := target.Statuses[index]
	s.battle.action = 0
	if item.Phase == phaseStatusExpire {
		if status.ExpireMs == s.battle.elapsedMS {
			s.expireTimedStatus(target, status)
		}
		return
	}
	if !target.alive() || s.battle.elapsedMS >= status.ExpireMs {
		return
	}
	s.applyPeriodicStatus(target, status)
	if target.alive() {
		s.scheduleStatusTick(target, status)
	}
}

// expireTimedStatus 在自然到期前补结阶段技能的末次周期效果，期间发生续期时保留新版本。
func (s *StatusSystem) expireTimedStatus(target *unit, status StatusInstance) {
	aura := status.Config.phase
	if aura != nil && target.alive() && aura.Next == s.battle.elapsedMS {
		s.tickAura(target, status)
		if i := target.statusIndex(status.InstanceID); i < 0 || target.Statuses[i].Version != status.Version {
			return
		}
	}
	s.removeStatus(target, status.InstanceID)
	if aura != nil && target.alive() {
		s.onAuraExpired(target, aura)
	}
}

// removeStatus 按实例移除状态，供到期及后续驱散效果复用。
func (s *StatusSystem) removeStatus(target *unit, instanceID uint64) bool {
	index := target.statusIndex(instanceID)
	if index < 0 {
		return false
	}
	old := s.battle.attackInterval(target)
	status := target.Statuses[index]
	target.Statuses = slices.Delete(target.Statuses, index, index+1)
	report := s.battle.emitStatus(pb.BattleEventType_BATTLE_EVENT_TYPE_STATUS_REMOVED, target, status)
	s.syncStatusSpeed(target, old, report)
	return true
}

// applyPeriodicStatus 分派技能自定义的周期效果，普通周期数值交给统一结算入口。
func (s *StatusSystem) applyPeriodicStatus(target *unit, status StatusInstance) {
	if status.Config.phase != nil {
		s.tickAura(target, status)
		return
	}
	result := s.battle.setup.Strategies.Statuses.Tick(status)
	s.battle.settlePeriodic(target, status, result)
}

// tickPeriodic 结算单位的周期状态效果。
func (s *StatusSystem) tickPeriodic(actor *unit) {
	for _, status := range actor.Statuses {
		if !actor.alive() {
			return
		}
		if status.Config.DurationMS == 0 && status.IsActive() {
			s.applyPeriodicStatus(actor, status)
		}
	}
}

// expireStatuses 更新并清理到期状态。
func (s *StatusSystem) expireStatuses(actor *unit) {
	if len(actor.Statuses) == 0 {
		return
	}
	old := s.battle.attackInterval(actor)
	previous := slices.Clone(actor.Statuses)
	actor.Statuses = s.battle.setup.Strategies.Statuses.Expire(actor.Statuses)
	var report *pb.BattleEvent
	for _, status := range previous {
		if actor.statusIndex(status.InstanceID) < 0 {
			report = s.battle.emitStatus(pb.BattleEventType_BATTLE_EVENT_TYPE_STATUS_REMOVED, actor, status)
		}
	}
	s.syncStatusSpeed(actor, old, report)
}

// StatusSnapshot 导出在场状态的独立快照，新加入者可从快照序号继续接收后续事件。
func (s *StatusSystem) StatusSnapshot() []*pb.BattleStatusView {
	var result []*pb.BattleStatusView
	for _, u := range s.battle.units {
		for _, status := range u.Statuses {
			result = append(result, &pb.BattleStatusView{
				UnitId: u.Config.InstanceID, StatusId: status.Config.ID, InstanceId: status.InstanceID,
				Version: status.Version, ExpireMs: status.ExpireMs, RemainingTurns: int32(status.Remaining),
				SourceId: status.SourceID,
			})
		}
	}
	return result
}

// syncStatusSpeed 同步玩家状态变动导致的行动时间变化，供客户端重排行动。
func (s *StatusSystem) syncStatusSpeed(actor *unit, old int64, report *pb.BattleEvent) {
	if s.battle.byID[actor.Config.InstanceID] != actor || actor.Config.Team != pb.BattleTeam_BATTLE_TEAM_ATTACKER || old == s.battle.attackInterval(actor) {
		return
	}
	s.battle.adjustReady(actor, old)
	if report != nil {
		report.UpdatedControl = s.battle.control(actor)
	}
}

// defenseModifier 在启用阶段技能的战斗中限制叠加减防，正向加成仍独立计算。
func (sys *StatusSystem) defenseModifier(u *unit) int64 {
	const maxDefenseReduction = 20
	change := sys.unitModifier(u).DefenseFlat
	if sys.battle.hasPhaseSkills {
		var reduction int64
		for _, s := range u.Statuses {
			reduction += min(0, s.Config.Modifier.DefenseFlat)
		}
		change += max(0, -maxDefenseReduction-reduction)
	}
	return change
}

// StatusRegistry 按状态类型注册施加和周期处理器，控制与属性效果分别由 Restrictions 和 Modifier 汇总。
type StatusRegistry map[pb.StatusType]StatusPolicy

// DefaultStatusHandler 构造内置状态策略注册表。
func DefaultStatusHandler() StatusRegistry {
	return StatusRegistry{
		pb.StatusType_STATUS_TYPE_DOT: periodicStatusPolicy{damage: true},
		pb.StatusType_STATUS_TYPE_HOT: periodicStatusPolicy{damage: false},
	}
}

type periodicStatusPolicy struct {
	damage bool
}

// Apply 根据配置添加或更新周期状态。
func (periodicStatusPolicy) Apply(statuses []StatusInstance, config StatusConfig) ([]StatusInstance, error) {
	return append(statuses, StatusInstance{Config: config, Remaining: config.DurationTurns}), nil
}

// Tick 计算一次周期状态触发的结果。
func (p periodicStatusPolicy) Tick(status StatusInstance) StatusTickResult {
	if p.damage {
		return StatusTickResult{Damage: status.Config.Potency}
	}
	return StatusTickResult{Heal: status.Config.Potency}
}

// Apply 根据配置添加或更新目标状态。
func (r StatusRegistry) Apply(statuses []StatusInstance, config StatusConfig) ([]StatusInstance, error) {
	if policy := r[config.Kind]; policy != nil {
		return policy.Apply(statuses, config)
	}
	return append(statuses, StatusInstance{Config: config, Remaining: config.DurationTurns}), nil
}

// Tick 计算一次周期状态触发的结果。
func (r StatusRegistry) Tick(status StatusInstance) StatusTickResult {
	if policy := r[status.Config.Kind]; policy != nil {
		return policy.Tick(status)
	}
	return StatusTickResult{}
}

// Has 判断指定类型的状态是否仍然有效。
func (StatusRegistry) Has(statuses []StatusInstance, kind pb.StatusType) bool {
	for _, status := range statuses {
		if status.IsActive() && status.Config.Kind == kind {
			return true
		}
	}
	return false
}

// Restrictions 合并生效中的控制状态，允许眩晕与沉默同时存在。
func (r StatusRegistry) Restrictions(statuses []StatusInstance) ActionRestrictions {
	var restrictions ActionRestrictions
	if r.Has(statuses, pb.StatusType_STATUS_TYPE_STUN) {
		restrictions.SkipAction = true
		restrictions.BlockGuard = true
	}
	if r.Has(statuses, pb.StatusType_STATUS_TYPE_SILENCE) {
		restrictions.BlockActiveSkill = true
	}
	return restrictions
}

// Modifier 逐条汇总属性，同一状态可以同时增减多项属性。
func (StatusRegistry) Modifier(statuses []StatusInstance) AttributeModifier {
	var modifier AttributeModifier
	for _, status := range statuses {
		if !status.IsActive() {
			continue
		}
		change := status.Config.Modifier
		modifier.AttackFlat += change.AttackFlat
		modifier.DefenseFlat += change.DefenseFlat
		modifier.SpeedFlat += change.SpeedFlat
	}
	return modifier
}

// Expire 更新状态剩余回合并移除已失效的状态。
func (StatusRegistry) Expire(statuses []StatusInstance) []StatusInstance {
	kept := statuses[:0]
	for _, status := range statuses {
		if status.Config.DurationMS > 0 {
			kept = append(kept, status)
			continue
		}
		status.Remaining--
		if status.Remaining > 0 {
			kept = append(kept, status)
		}
	}
	return kept
}

// PassiveAura 挂在状态实例上，刷新、驱散和到期均沿用版本化时间线。
type PassiveAura struct {
	skill.AuraInfo
	id         int32
	owner      *unit
	shield     *shieldState
	bonus      StatusBonus
	priority   int   // 同次出手的附伤按优先级从小到大结算。
	dispelWith int32 // 关联的主增益被驱散时一并移除。
}

// auraEvents 按施加顺序提供状态来源和独立事件，若触发后移除状态，调用方须停止遍历。
func (u *unit) auraEvents(yield func(*unit, PhaseContext) bool) {
	for i := range u.Statuses {
		status := &u.Statuses[i]
		a := status.Config.phase
		if a == nil || a.owner == nil {
			continue
		}
		if !yield(a.owner, PhaseContext{SourceID: a.id, Aura: a, status: status}) {
			return
		}
	}
}

// emitFirstStatus 按目标的状态顺序派发，Actor 是施加者。成功后状态可能已被移除，停止遍历。
func (s *SkillSystem) emitFirstStatus(owner, target *unit, event EventType) {
	if len(owner.phases.listeners[event]) == 0 {
		return
	}
	for source, ctx := range target.auraEvents {
		ctx.Actor = PhaseUnit{source}
		if s.emitPhase(owner, target, event, ctx) != 0 {
			return
		}
	}
}

// EventStatus 只返回事件状态的类型、到期时刻与周期间隔，避免外部修改状态实例。
func (c *PhaseContext) EventStatus() (kind pb.StatusType, expires, interval int64) {
	if c.status == nil {
		return 0, 0, 0
	}
	return c.status.Config.Kind, c.status.ExpireMs, c.status.Config.IntervalMS
}

// bonusAura 查找参与本次计算的增益状态。
func (u *unit) bonusAura(kind StatusBonus) *PassiveAura {
	for _, status := range u.Statuses {
		if a := status.Config.phase; a != nil && a.bonus == kind {
			return a
		}
	}
	return nil
}

// statusValue 读取目标身上同一被动的当前状态值。
func (c *PhaseContext) statusValue(target PhaseUnit) int64 {
	if old := target.u.aura(c.ID, nil); old != nil {
		return old.Value
	}
	return 0
}

// grantBonus 写入不改变基础面板的限时强化。
func (c *PhaseContext) grantBonus(target PhaseUnit, duration int64, kind StatusBonus, value int64) {
	c.applyAura(target, &PassiveAura{AuraInfo: skill.AuraInfo{Value: value}, bonus: kind}, duration, pb.StatusType_STATUS_TYPE_ATTRIBUTE_MODIFIER)
}

// reserveHit 记录下一次命中的附伤方式与结算顺序，出手前统一取快照。
func (c *PhaseContext) reserveHit(target PhaseUnit, duration int64, kind StatusBonus, value int64, priority int, dispelWith int32) {
	c.applyAura(target, &PassiveAura{AuraInfo: skill.AuraInfo{Value: value}, bonus: kind, priority: priority, dispelWith: dispelWith}, duration, pb.StatusType_STATUS_TYPE_ATTRIBUTE_MODIFIER)
}

// sharedAura 同名增减益只刷新。需分别归属的毒、灼烧和印记按施加者区分。
func sharedAura(prev, next StatusInstance) bool {
	if aura := next.Config.phase; aura != nil {
		return !aura.PerSource
	}
	return next.Config.Shared && prev.PassiveID == next.PassiveID
}

// aura 找到指定的被动状态，未指定来源时匹配任意来源。
func (u *unit) aura(id int32, owner *unit) *PassiveAura {
	for _, s := range u.Statuses {
		if aura := s.Config.phase; aura != nil && aura.id == id && (owner == nil || aura.owner == owner) {
			return aura
		}
	}
	return nil
}

// removeAura 以指针身份移除本次状态，避免误删已刷新的新实例。
func (sys *StatusSystem) removeAura(target *unit, aura *PassiveAura) {
	for _, s := range target.Statuses {
		if aura != nil && s.Config.phase == aura {
			sys.removeStatus(target, s.InstanceID)
			return
		}
	}
}

// putAura 统一创建带来源的状态；周期最后一次在到期时处理。
func (sys *StatusSystem) putAura(target *unit, aura *PassiveAura, duration int64, kind pb.StatusType, mod AttributeModifier) {
	if target == nil || !target.alive() || duration <= 0 {
		return
	}
	// 沿用战报和重连快照中的状态标识，联动判定使用来源技能编号。
	cfg := StatusConfig{
		ID: "jade_" + strconv.Itoa(int(aura.id)), Kind: kind, DurationMS: duration,
		Modifier: mod, phase: aura,
	}
	if kind == pb.StatusType_STATUS_TYPE_HOT || kind == pb.StatusType_STATUS_TYPE_DOT {
		cfg.IntervalMS = 1000
	}
	if err := sys.applyStatusFrom(aura.owner, target, "", cfg, &passiveReport{id: aura.id}); err != nil {
		// 数值来自已校验的技能效果配置，超出战斗时钟范围时仅取消该效果。
		sys.battle.emit(pb.BattleEventType_BATTLE_EVENT_TYPE_ACTION_CANCELLED,
			aura.owner.Config.InstanceID, target.Config.InstanceID, "", cfg.ID, 0, target.HP, target.HP,
			eventInfo{Reason: pb.BattleEventReason_BATTLE_EVENT_REASON_EFFECT_ERROR}, nil)
	}
}

// applyBuff 添加或刷新基础属性增减状态。
func (sys *StatusSystem) applyBuff(owner, target *unit, id int32, duration int64, mod AttributeModifier) {
	if target == nil {
		return
	}
	sys.putAura(target, &PassiveAura{id: id, owner: owner}, duration, pb.StatusType_STATUS_TYPE_ATTRIBUTE_MODIFIER, mod)
}

// isControl 判断是否为可净化的控制类型。
func isControl(kind pb.StatusType) bool {
	return kind == pb.StatusType_STATUS_TYPE_STUN || kind == pb.StatusType_STATUS_TYPE_SILENCE
}

// cleanse 先解眩晕，后解沉默，每次只解除一个控制。
func (sys *StatusSystem) cleanse(target *unit) bool {
	for _, kind := range []pb.StatusType{pb.StatusType_STATUS_TYPE_STUN, pb.StatusType_STATUS_TYPE_SILENCE} {
		for _, s := range target.Statuses {
			if s.Config.Kind == kind {
				return sys.removeStatus(target, s.InstanceID)
			}
		}
	}
	return false
}

// isBeneficial 只将正属性、持续治疗、护盾和可用的强化纳入驱散池。
func isBeneficial(s StatusInstance) bool {
	m := s.Config.Modifier
	if m.AttackFlat > 0 || m.DefenseFlat > 0 || m.SpeedFlat > 0 || s.Config.Kind == pb.StatusType_STATUS_TYPE_HOT {
		return true
	}
	a := s.Config.phase
	return a != nil && (a.shield != nil || a.bonus != skill.NoBonus)
}

// appliedControl 查找事件对应的新控制，不修改事件或单位。
func (c *PhaseContext) appliedControl() *StatusInstance {
	statuses := c.Target.u.Statuses
	for i := len(statuses) - 1; i >= 0; i-- {
		s := &statuses[i]
		if s.Config.ID == c.StatusID && isControl(s.Config.Kind) {
			return s
		}
	}
	return nil
}

// ControlApplied 判断事件中是否存在新增控制。
func (c *PhaseContext) ControlApplied() bool { return c.appliedControl() != nil }

// RemoveControl 移除本次施加的控制。
func (c *PhaseContext) RemoveControl() {
	if s := c.appliedControl(); s != nil {
		c.battle.removeStatus(c.Target.u, s.InstanceID)
	}
}

// Dispel 驱散首个可移除增益并处理关联状态和护盾的结束回调。
func (c *PhaseContext) Dispel() bool {
	return c.battle.dispelStatus(c.Target.u)
}

// dispelStatus 按施加顺序移除首个可驱散状态，同步清理附属增益及护盾。
func (sys *StatusSystem) dispelStatus(target *unit) bool {
	for _, s := range target.Statuses {
		if !isBeneficial(s) {
			continue
		}
		ok := sys.removeStatus(target, s.InstanceID)
		if s.PassiveID != 0 {
			for i := len(target.Statuses) - 1; i >= 0; i-- {
				if a := target.Statuses[i].Config.phase; a != nil && a.dispelWith == s.PassiveID {
					sys.removeAura(target, a)
				}
			}
		}
		if a := s.Config.phase; a != nil && a.shield != nil {
			sys.battle.onShieldEnd(target, a, false)
		}
		return ok
	}
	return false
}

// ControlImmune 判断目标是否免疫控制。
func (c *PhaseContext) ControlImmune() bool {
	return c.Target.u.bonusAura(skill.ControlImmunity) != nil
}

// Silence 施加带被动来源的沉默状态。
func (c *PhaseContext) Silence(duration int64) {
	c.battle.putAura(c.Target.u, &PassiveAura{owner: c.Owner.u, id: c.ID}, duration, pb.StatusType_STATUS_TYPE_SILENCE, AttributeModifier{})
}

// ownAura 查找自己在当前目标上施加的同源状态。
func (c *PhaseContext) ownAura() *PassiveAura { return c.Target.u.aura(c.ID, c.Owner.u) }

// applyAura 为指定目标挂上当前被动的状态与周期数据。
func (c *PhaseContext) applyAura(target PhaseUnit, a *PassiveAura, duration int64, kind pb.StatusType) {
	a.owner, a.id = c.Owner.u, c.ID
	c.battle.putAura(target.u, a, duration, kind, AttributeModifier{})
}

// HasAura 判断单位身上是否存在任意来源的指定状态。
func (u PhaseUnit) HasAura(id int32) bool { return u.u.aura(id, nil) != nil }

// transferAura 复制原始状态的来源与下一跳时间，保持剩余持续时间。
func (c *PhaseContext) transferAura(target PhaseUnit, a PassiveAura) {
	c.battle.putAura(target.u, &a, c.Duration, c.status.Config.Kind, AttributeModifier{})
}

// tickAura 按状态类型派发周期治疗、伤害与已暂缓的扣血，不计入原技能命中。
func (sys *StatusSystem) tickAura(target *unit, s StatusInstance) {
	a := s.Config.phase
	a.Next = sys.battle.elapsedMS + s.Config.IntervalMS
	switch {
	case s.Config.Kind == pb.StatusType_STATUS_TYPE_HOT:
		sys.battle.heal(a.owner, target, a.id, a.Value, false, &s)
	case a.Wound != nil:
		sys.battle.emitPhase(a.owner, target, skill.EventDeferredTick, PhaseContext{SourceID: a.id, Stage: skill.PhasePeriodic, Aura: a, status: &s})
	case s.Config.Kind == pb.StatusType_STATUS_TYPE_DOT:
		sys.battle.dealDamage(a.owner, target, a.id, sys.battle.baseDamage(a.owner, target, a.Value), false, &s)
		sys.battle.emitPhase(a.owner, target, skill.EventDOTTick, PhaseContext{SourceID: a.id, Aura: a})
	}
}

// onAuraExpired 在自然到期时结算护盾与印记，提前移除不重复执行。
func (sys *StatusSystem) onAuraExpired(target *unit, a *PassiveAura) {
	if a.shield != nil {
		sys.battle.onShieldEnd(target, a, false)
	}
	sys.battle.emitPhase(a.owner, target, skill.EventStatusExpired, PhaseContext{SourceID: a.id, Stage: skill.PhaseExpired, Aura: a})
}

// onUnitDeath 使用死亡时的状态快照派发，按实例声明提前摘除，避免连锁死亡重复结算。
func (sys *StatusSystem) onUnitDeath(target *unit) {
	for _, s := range slices.Clone(target.Statuses) {
		a := s.Config.phase
		if a == nil {
			continue
		}
		if a.State != nil && a.State.RemoveOnDeath() {
			sys.removeAura(target, a)
		}
		event := PhaseContext{SourceID: a.id, Stage: skill.PhaseDied, Aura: a, status: &s, Duration: s.ExpireMs - sys.battle.elapsedMS}
		sys.battle.emitPhase(a.owner, target, skill.EventStatusOwnerDied, event)
	}
}
