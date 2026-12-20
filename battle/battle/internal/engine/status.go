package engine

import (
	"fmt"
	"math"

	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
)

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

// statusIndex 定位本场唯一状态实例。
func (u *unit) statusIndex(id uint64) int {
	for index := range u.Statuses {
		if u.Statuses[index].InstanceID == id {
			return index
		}
	}
	return -1
}

// applyStatus 施加没有被动来源的初始状态或战中增益。
func (b *Battle) applyStatus(
	source, target *unit, skillID string, config StatusConfig,
) error {
	return b.applyStatusFrom(source, target, skillID, config, nil)
}

// applyStatusFrom 同来源限时状态刷新时一并更新被动编号，其他状态独立加入。
func (b *Battle) applyStatusFrom(
	source, target *unit, skillID string, config StatusConfig, passive *passiveReport,
) error {
	if err := config.Validate(); err != nil {
		return err
	}
	if b.jadeEnabled && jadeControl(config.Kind) && target.aura(jadeImmunity, nil) != nil {
		return nil
	}
	old := b.attackInterval(target)
	instance := StatusInstance{Config: config, Remaining: config.DurationTurns, SourceID: source.Config.InstanceID, SkillID: skillID, Version: 1}
	if passive != nil {
		instance.PassiveID = passive.id
	}
	if config.DurationMS > 0 {
		durationMS := config.DurationMS
		if b.elapsedMS > math.MaxInt64-durationMS {
			return fmt.Errorf("状态 %s 到期毫秒时间溢出", config.ID)
		}
		instance.ExpireMs = b.elapsedMS + durationMS
		for index, previous := range target.Statuses {
			if previous.Config.DurationMS > 0 && previous.Config.ID == config.ID && (previous.SourceID == instance.SourceID || jadeShared(previous, instance)) {
				instance.InstanceID = previous.InstanceID
				instance.Version = previous.Version + 1
				target.Statuses[index] = instance
				b.scheduleStatus(target, instance)
				report := b.emitStatus(pb.BattleEventType_BATTLE_EVENT_TYPE_STATUS_APPLIED, target, instance)
				if config.jade != nil {
					b.jadePrompt(report, config.jade.id)
				} else {
					passive.record(report)
				}
				b.syncStatusSpeed(target, old, report)
				b.notifyStatus(source, target, skillID, config.ID)
				return nil
			}
		}
	}
	statuses, err := b.strategies.Statuses.Apply(target.Statuses, config)
	if err != nil {
		return err
	}
	target.Statuses = statuses
	var report *pb.BattleEvent
	for index, status := range statuses {
		if status.InstanceID != 0 {
			continue
		}
		b.nextStatus++
		instance.InstanceID = b.nextStatus
		// 保留状态策略对配置与剩余回合的处理结果。
		instance.Config, instance.Remaining = status.Config, status.Remaining
		target.Statuses[index] = instance
		b.scheduleStatus(target, instance)
		report = b.emitStatus(pb.BattleEventType_BATTLE_EVENT_TYPE_STATUS_APPLIED, target, instance)
		if config.jade != nil {
			b.jadePrompt(report, config.jade.id)
		} else {
			passive.record(report)
		}
	}
	b.syncStatusSpeed(target, old, report)
	b.notifyStatus(source, target, skillID, config.ID)
	return nil
}

// scheduleStatus 安排到期和首次周期任务，刷新版本使历史任务自动失效。
func (b *Battle) scheduleStatus(target *unit, status StatusInstance) {
	if status.Config.DurationMS == 0 {
		return
	}
	b.schedule(&timelineItem{ElapsedMs: status.ExpireMs, Phase: phaseStatusExpire, Actor: target, StatusID: status.InstanceID, StatusVersion: status.Version})
	b.scheduleStatusTick(target, status)
}

// scheduleStatusTick 只安排严格早于到期时刻的周期任务。魂玉按秒计数的最后一跳由到期任务处理。
func (b *Battle) scheduleStatusTick(target *unit, status StatusInstance) {
	interval := status.Config.IntervalMS
	if interval <= 0 {
		return
	}
	if j := status.Config.jade; j != nil {
		if j.next <= b.elapsedMS {
			j.next = b.elapsedMS + interval
		}
		interval = j.next - b.elapsedMS
	}
	if interval >= status.ExpireMs-b.elapsedMS {
		return
	}
	b.schedule(&timelineItem{ElapsedMs: b.elapsedMS + interval, Phase: phaseStatusTick, Actor: target, StatusID: status.InstanceID, StatusVersion: status.Version})
}

// handleStatusTask 忽略已移除或被刷新的任务，不让旧任务误删新状态。
func (b *Battle) handleStatusTask(item *timelineItem) {
	target := item.Actor
	index := target.statusIndex(item.StatusID)
	if index < 0 {
		return
	}
	status := target.Statuses[index]
	if status.Version != item.StatusVersion {
		return
	}
	b.action = 0
	if item.Phase == phaseStatusExpire {
		if status.ExpireMs == b.elapsedMS {
			if j := status.Config.jade; j != nil && target.alive() && j.next == b.elapsedMS {
				b.jadeTick(target, status)
				if i := target.statusIndex(status.InstanceID); i < 0 || target.Statuses[i].Version != status.Version {
					return
				}
			}
			b.removeStatus(target, status.InstanceID)
			if j := status.Config.jade; j != nil && target.alive() {
				b.jadeExpired(target, j)
			}
		}
		return
	}
	if target.alive() && b.elapsedMS < status.ExpireMs {
		b.applyPeriodicStatus(target, status)
		if target.alive() {
			b.scheduleStatusTick(target, status)
		}
	}
}

// removeStatus 按实例移除状态，供到期及后续驱散效果复用。
func (b *Battle) removeStatus(target *unit, instanceID uint64) bool {
	index := target.statusIndex(instanceID)
	if index < 0 {
		return false
	}
	old := b.attackInterval(target)
	status := target.Statuses[index]
	copy(target.Statuses[index:], target.Statuses[index+1:])
	last := len(target.Statuses) - 1
	target.Statuses[last] = StatusInstance{}
	target.Statuses = target.Statuses[:last]
	report := b.emitStatus(pb.BattleEventType_BATTLE_EVENT_TYPE_STATUS_REMOVED, target, status)
	b.syncStatusSpeed(target, old, report)
	return true
}

// emitStatus 记录施加、刷新或移除事件，客户端通过实例编号区分同名状态。
func (b *Battle) emitStatus(kind pb.BattleEventType, target *unit, status StatusInstance) *pb.BattleEvent {
	event := b.emit(
		kind, status.SourceID, target.Config.InstanceID, status.SkillID, status.Config.ID,
		0, target.HP, target.HP,
		eventInfo{EffectType: pb.EffectType_EFFECT_TYPE_APPLY_STATUS, StatusType: status.Config.Kind}, nil,
	)
	setStatusEvent(event, status)
	return event
}

// setStatusEvent 保留状态来源和版本，周期与移除事件不重复提示被动。
func setStatusEvent(event *pb.BattleEvent, status StatusInstance) {
	event.PassiveId = status.PassiveID
	event.StatusInstanceId = status.InstanceID
	event.StatusExpireMs = status.ExpireMs
	event.StatusVersion = status.Version
}

// applyPeriodicStatus 按状态策略执行一次周期伤害或治疗。
func (b *Battle) applyPeriodicStatus(target *unit, status StatusInstance) {
	if status.Config.jade != nil {
		b.jadeTick(target, status)
		return
	}
	result := b.strategies.Statuses.Tick(status)
	if result.Damage > 0 {
		var broken []*jadeAura
		source := b.inputs[status.SourceID]
		if source != nil {
			result.Damage = source.actor.damageAgainst(target, result.Damage, pb.EffectType_EFFECT_TYPE_UNSPECIFIED)
			if b.jadeEnabled {
				result.Damage, broken = b.jadeAbsorb(source.actor, target, result.Damage)
			}
		}
		before := target.HP
		amount := min(result.Damage, before)
		target.HP -= amount
		event := b.emit(
			pb.BattleEventType_BATTLE_EVENT_TYPE_DAMAGE,
			status.SourceID, target.Config.InstanceID, status.SkillID, status.Config.ID,
			amount, before, target.HP, eventInfo{StatusType: status.Config.Kind}, nil,
		)
		setStatusEvent(event, status)
		if source != nil {
			b.notifyDamage(source.actor, target, status.SkillID, status.Config.ID, amount, false)
		}
		for _, shield := range broken {
			b.jadeShieldEnd(target, shield, true)
		}
	}
	if result.Heal > 0 && target.alive() {
		if b.jadeEnabled {
			result.Heal = b.jadeHealingAmount(target, result.Heal)
		}
		before := target.HP
		amount := min(result.Heal, target.Config.MaxHP-before)
		target.HP += amount
		event := b.emit(
			pb.BattleEventType_BATTLE_EVENT_TYPE_HEAL,
			status.SourceID, target.Config.InstanceID, status.SkillID, status.Config.ID,
			amount, before, target.HP, eventInfo{StatusType: status.Config.Kind}, nil,
		)
		setStatusEvent(event, status)
		if source := b.inputs[status.SourceID]; source != nil {
			b.notifyHeal(source.actor, target, status.SkillID, status.Config.ID, amount)
		}
	}
}
