package engine

import "github.com/gogu-x/gogs/battle/battle/internal/trigger/event"

// OnDamage 注册本场伤害结算后的处理函数，按注册顺序同步执行。
func (b *Battle) OnDamage(handler func(event.Context)) {
	b.onDamage = append(b.onDamage, handler)
}

// OnHeal 注册本场治疗结算后的处理函数，按注册顺序同步执行。
func (b *Battle) OnHeal(handler func(event.Context)) {
	b.onHeal = append(b.onHeal, handler)
}

// registerHealthTriggers 固定同一击的触发顺序，先受伤，再暴击，最后死亡。
func (b *Battle) registerHealthTriggers() {
	b.OnDamage(b.triggerHealth)
	b.OnDamage(b.triggerCritical)
	b.OnDamage(b.triggerDeath)
	b.OnHeal(b.triggerHealth)
}

// notifyDamage 将本次实际扣血量和扣血后的状态交给已注册的伤害处理函数。
func (b *Battle) notifyDamage(source, target *unit, skillID, statusID string, amount int64, critical bool) {
	// 没有实际扣血时，暴击、死亡和受伤都不触发。
	if amount <= 0 {
		return
	}
	ctx := event.Context{
		Kind: event.Damaged, Source: source.eventUnit(), Target: target.eventUnit(),
		SkillID: skillID, StatusID: statusID, Amount: amount, Critical: critical,
		TargetHP: target.HP, TargetMaxHP: target.Config.MaxHP,
	}
	for _, handler := range b.onDamage {
		handler(ctx)
	}
	if b.jadeEnabled {
		if !target.alive() {
			b.jadeDeath(target)
		}
		if critical && source.alive() {
			b.jadeCritical(source)
		}
	}
	if !b.lifestealing && source.Config.DamageModifiers.Lifesteal > 0 && source.Config.Team != target.Config.Team &&
		source.alive() && source.HP < source.Config.MaxHP {
		// 只按实际扣血量回复，吸血无独立被动编号，不触发直接治疗联动。
		b.lifestealing = true
		b.jadeHeal(source, source, 0, jadeScale(amount, source.Config.DamageModifiers.Lifesteal), false, nil)
		b.lifestealing = false
	}
}

// notifyHeal 将实际恢复量交给已注册的治疗处理函数，溢出治疗不计入。
func (b *Battle) notifyHeal(source, target *unit, skillID, statusID string, amount int64) {
	// 满血时仍可记录治疗战报，但不触发回血被动。
	if amount <= 0 {
		return
	}
	ctx := event.Context{
		Kind: event.Heal, Source: source.eventUnit(), Target: target.eventUnit(),
		SkillID: skillID, StatusID: statusID, Amount: amount,
		TargetHP: target.HP, TargetMaxHP: target.Config.MaxHP,
	}
	for _, handler := range b.onHeal {
		handler(ctx)
	}
	if b.jadeEnabled {
		b.jadePulseOnHeal(target)
	}
}

// triggerHealth 直接派发本次受伤或回血事件。
func (b *Battle) triggerHealth(ctx event.Context) {
	b.dispatch(ctx, SkillConfig{ID: ctx.SkillID})
}

// triggerCritical 只有本次伤害发生暴击时才通知暴击被动。
func (b *Battle) triggerCritical(ctx event.Context) {
	if !ctx.Critical {
		return
	}
	ctx.Kind = event.Critical
	b.dispatch(ctx, SkillConfig{ID: ctx.SkillID})
}

// triggerDeath 按这一击刚结算时的生命值判断，避免后续反伤或治疗改变判定。
func (b *Battle) triggerDeath(ctx event.Context) {
	if ctx.TargetHP != 0 {
		return
	}
	ctx.Kind = event.Death
	b.dispatch(ctx, SkillConfig{ID: ctx.SkillID})
}
