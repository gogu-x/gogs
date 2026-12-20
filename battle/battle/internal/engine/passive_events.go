package engine

import (
	"github.com/gogu-x/gogs/battle/battle/internal/trigger/event"
	"github.com/gogu-x/gogs/battle/battle/internal/trigger/ondeath"
)

// passiveListener 在单位入场时按事件、入场顺序和被动携带顺序绑定。
type passiveListener struct {
	owner *unit
	cfg   *PassiveConfig
}

// eventUnit 提取事件判定所需的身份和阵营，避免向处理器暴露可变单位。
func (u *unit) eventUnit() event.Unit {
	return event.Unit{ID: u.Config.InstanceID, Team: u.Config.Team}
}

// StartPassives 在所有初始成员和状态就绪后启动一次监听，避免队员漏掉初始事件。
func (b *Battle) StartPassives() {
	if b.listeners != nil {
		return
	}
	b.listeners = make(map[event.Kind][]passiveListener)
	b.registerHealthTriggers()
	for _, actor := range b.units {
		b.bindPassives(actor)
	}
	for _, actor := range b.units {
		b.notifyInitialStatuses(actor)
	}
	b.checkInputEnd()
}

// bindPassives 只订阅结算后的效果，伤害前修饰仍按当前目标单独判定。
func (b *Battle) bindPassives(owner *unit) {
	for i := range owner.Config.PassiveSynergies {
		cfg := &owner.Config.PassiveSynergies[i]
		if cfg.Handler.Trigger != nil {
			kind := cfg.Condition.Event
			b.listeners[kind] = append(b.listeners[kind], passiveListener{owner: owner, cfg: cfg})
		}
	}
}

// pendingTrigger 同时保留触发事件快照和本次原技能，避免联动效果丢失原技能参数。
type pendingTrigger struct {
	context event.Context
	skill   SkillConfig
	core    *passiveReport
}

// dispatch 派发攻击、生命变化或状态事件。
func (b *Battle) dispatch(ctx event.Context, skill SkillConfig) {
	b.dispatchTrigger(pendingTrigger{context: ctx, skill: skill})
}

// dispatchTrigger 按事件发生顺序处理联动。同一条派生链上，每个单位的同一被动最多响应一次。
func (b *Battle) dispatchTrigger(trigger pendingTrigger) {
	if len(b.listeners[trigger.context.Kind]) == 0 {
		return
	}
	b.pending = append(b.pending, trigger)
	if len(b.pending) > 1 {
		return
	}
	fired := make(map[passiveListener]bool)
	for i := 0; i < len(b.pending); i++ {
		current := b.pending[i].context
		for _, listener := range b.listeners[current.Kind] {
			owner, cfg := listener.owner, listener.cfg
			if !owner.alive() && !ondeath.Match(current, owner.eventUnit(), event.Self) {
				continue
			}
			if fired[listener] || !owner.triggers.Match(cfg.ID, cfg.Condition, current, owner.eventUnit(), b.elapsedMS, b.rng) {
				continue
			}
			fired[listener] = true
			cfg.Handler.Trigger(*cfg, PassiveContext{
				battle: b, actor: owner, skill: b.pending[i].skill, Event: current,
				report: &passiveReport{id: cfg.ID}, core: b.pending[i].core,
			})
		}
	}
	clear(b.pending)
	b.pending = b.pending[:0]
}

// notifyStatus 在状态已写入、刷新和速度同步完成后发布事件。
func (b *Battle) notifyStatus(source, target *unit, skillID, statusID string) {
	if b.jadeEnabled && b.listeners != nil {
		b.jadeEvade(target, statusID)
	}
	b.dispatch(event.Context{
		Kind: event.StatusApplied, Source: source.eventUnit(), Target: target.eventUnit(),
		SkillID: skillID, StatusID: statusID,
	}, SkillConfig{ID: skillID})
}

// notifyInitialStatuses 确保初始状态只在开战或增援成功后触发，避免访问尚未入场的单位。
func (b *Battle) notifyInitialStatuses(actor *unit) {
	for _, status := range actor.Config.InitialStatus {
		b.notifyStatus(actor, actor, "", status.ID)
	}
}
