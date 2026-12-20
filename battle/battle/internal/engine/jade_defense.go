package engine

import (
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
)

type jadeBarrier struct {
	attacker *unit
	absorbed int64
}

type jadeWound struct {
	original  int64
	ticks     int64
	cancelled int64
}

// jadeShield 同名护盾刷新到较大剩余量；保持已吸收数及最后的攻击者。
func (b *Battle) jadeShield(owner, target *unit, id int32, amount, duration int64) {
	if amount <= 0 || !target.alive() {
		return
	}
	barrier := &jadeBarrier{}
	if old := target.aura(id, nil); old != nil {
		amount = max(old.value, amount)
		barrier = old.shield
	}
	b.putAura(target, &jadeAura{owner: owner, id: id, value: amount, shield: barrier}, duration, pb.StatusType_STATUS_TYPE_ATTRIBUTE_MODIFIER, AttributeModifier{})
}

// jadeProtect 在重击预警或生命首次跌破阈值时按站位响应。
func (b *Battle) jadeProtect(owner, target *unit) {
	j := b.useJade(owner, jadeHeartGuard)
	if j == nil {
		return
	}
	if branch := owner.jade(jadeRampart); branch != nil {
		j = branch
	}
	b.jadeShield(owner, target, jadeHeartGuard, jadeScale(owner.Config.MaxHP, j.p[0]), j.p[1])
	if owner.jade(jadeRampart) != nil {
		b.jadeNotice(owner, target, jadeRampart)
	}
}

// jadeWindup 在锁定目标时就能生成护盾，不依赖玩家是否按下格挡。
func (b *Battle) jadeWindup(target *unit) {
	for _, owner := range b.jadeOrder(target, true, false, nil) {
		b.jadeProtect(owner, target)
	}
}

// jadeAbsorb 逐个消耗护盾，记录破盾事件，在本次扣血后再触发反震。
func (b *Battle) jadeAbsorb(actor, target *unit, amount int64) (int64, []*jadeAura) {
	var broken []*jadeAura
	for _, s := range target.Statuses {
		j := s.Config.jade
		if j == nil || j.shield == nil || amount <= 0 {
			continue
		}
		absorb := min(amount, j.value)
		amount -= absorb
		j.value -= absorb
		j.shield.attacker = actor
		j.shield.absorbed += absorb
		if j.value == 0 {
			broken = append(broken, j)
		}
	}
	for _, j := range broken {
		b.removeAura(target, j)
	}
	return amount, broken
}

// jadeShieldEnd 破盾提供还锋，反震也允许在未破盾而自然消失时触发。
func (b *Battle) jadeShieldEnd(target *unit, j *jadeAura, broken bool) {
	owner := j.owner
	if broken && target.alive() {
		if link := b.useJade(owner, jadeReplyShield); link != nil {
			b.jadeBuff(owner, target, jadeReplyShield, link.p[0], link.p[1], AttributeModifier{})
		}
	}
	attacker := j.shield.attacker
	if j.id != jadeHeartGuard || attacker == nil || attacker.Config.Team == owner.Config.Team || !attacker.alive() {
		return
	}
	if branch := owner.jade(jadeReflectShield); branch != nil {
		damage := min(jadeScale(j.shield.absorbed, branch.p[0]), jadeScale(b.unitAttack(owner), branch.p[1]))
		b.jadeHurt(owner, attacker, jadeReflectShield, damage, false, nil)
	}
}

// jadeBeforeDamage 处理普攻必暴和借势、直接减伤、护盾吸收与镇岳暂缓。
func (b *Battle) jadeBeforeDamage(actor, target *unit, res *EffectResolution, hit *strike) []*jadeAura {
	if res.Amount <= 0 {
		return nil
	}
	if hit != nil {
		if hit.basic && !hit.damaged {
			if j := actor.jade(jadeDoubleEdge); j != nil && j.count >= j.p[0] && b.jadeReady(actor, jadeDoubleEdge) {
				if !res.Critical {
					res.Amount = max(1, jadeScale(res.Amount, b.setup.Rules.CritMultiplierPermille))
				}
				hit.forced = true
				res.Critical = true
			}
			if j := actor.aura(jadeLeverage, nil); j != nil {
				res.Amount = jadeScale(res.Amount, 1000+j.value)
			}
		}
		if j := target.aura(jadeShelter, nil); j != nil {
			res.Amount = jadeScale(res.Amount, 1000-j.value)
		}
	}
	amount, broken := b.jadeAbsorb(actor, target, res.Amount)
	res.Amount = amount
	if hit == nil || amount <= 0 {
		return broken
	}
	if j := target.jade(jadeDeferWound); j != nil && jadeCompare(amount, target.Config.MaxHP, j.p[0], 1000) >= 0 {
		delayed := min(jadeScale(amount, j.p[1]), jadeScale(target.Config.MaxHP, j.p[3]))
		if delayed > 0 && b.useJade(target, jadeDeferWound) != nil {
			res.Amount -= delayed
			w := &jadeWound{original: delayed, ticks: j.p[2]}
			b.putAura(target, &jadeAura{id: jadeDeferWound, owner: target, wound: w, value: delayed}, w.ticks*1000, pb.StatusType_STATUS_TYPE_DOT, AttributeModifier{})
		}
	}
	return broken
}

// jadeWoundTick 均摊剩余暂缓量，余数留给后续周期，结清前不得再被格挡、护盾或暂缓。
func (b *Battle) jadeWoundTick(target *unit, j *jadeAura, s *StatusInstance) {
	w := j.wound
	if w.ticks <= 0 {
		return
	}
	amount := j.value / w.ticks
	j.value -= amount
	w.ticks--
	b.jadeHurt(target, target, jadeDeferWound, amount, false, s)
	if w.ticks == 0 && target.alive() {
		if branch := target.jade(jadeChime); branch != nil {
			amount = min(jadeScale(w.original, branch.p[0]), jadeScale(b.unitAttack(target), branch.p[1]))
			for _, enemy := range b.jadeOrder(target, false, false, nil) {
				b.jadeHurt(target, enemy, jadeChime, amount, false, nil)
			}
		}
	}
}

// jadeDirectHit 记录实际命中及全队印记伤害，完全吸收重击时仍确认格挡。
func (b *Battle) jadeDirectHit(actor, target *unit, hit *strike, report *pb.BattleEvent, amount int64, critical bool) {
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
		if hit.forced {
			b.useJade(actor, jadeDoubleEdge)
			if report != nil {
				report.TriggeredPassiveIds = append(report.TriggeredPassiveIds, jadeDoubleEdge)
			}
		}
		if buff := actor.aura(jadeLeverage, nil); buff != nil {
			b.removeAura(actor, buff)
			if report != nil {
				report.TriggeredPassiveIds = append(report.TriggeredPassiveIds, jadeLeverage)
			}
		}
		if target.alive() {
			if j := b.useJade(actor, jadeAbyss); j != nil {
				b.putAura(target, &jadeAura{id: jadeAbyss, owner: actor, mark: make(map[*unit]bool)}, j.p[0], pb.StatusType_STATUS_TYPE_ATTRIBUTE_MODIFIER, AttributeModifier{})
			}
		}
	}
	for _, s := range target.Statuses {
		j := s.Config.jade
		if j != nil && j.id == jadeAbyss && j.owner.Config.Team == actor.Config.Team {
			j.value += amount
			// 同次出手对该目标的多段均记录伤害，只计一次有效命中。
			if hit.damaged || j.ruptured {
				continue
			}
			j.mark[actor] = true
			if actor == j.owner {
				j.count++
			}
			if branch := j.owner.jade(jadeRupture); branch != nil {
				solo := b.jadeSolo(j.owner)
				j.ruptured = solo && j.count >= branch.p[2] || !solo && int64(len(j.mark)) >= branch.p[0]
			}
		}
	}
}

// jadeAfterDamage 按本次伤害的前后血量判定阈值，续脉限首个可响应者。
func (b *Battle) jadeAfterDamage(target *unit, hit *strike, hp, amount int64) {
	if !target.alive() {
		return
	}
	if hit.blocked && !hit.guarded {
		hit.guarded = true
		for _, ally := range b.jadeOrder(target, true, false, target) {
			if j := b.useJade(ally, jadeLeverage); j != nil {
				b.jadeBuff(ally, ally, jadeLeverage, j.p[0], j.p[1], AttributeModifier{})
			}
		}
		b.jadeWatch(target, b.useJade(target, jadeWatch))
	} else if !hit.blocked && amount > 0 {
		b.jadeWatch(target, b.countJade(target, jadeWatch, 1))
	}
	if amount <= 0 {
		return
	}
	for _, owner := range b.jadeOrder(target, true, false, nil) {
		if j := owner.jade(jadeHeartGuard); j != nil && jadeCrossed(target, hp, amount, j.p[2]) {
			b.jadeProtect(owner, target)
		}
		if j := owner.jade(jadeBrotherhood); owner != target && j != nil && jadeCrossed(target, hp, amount, j.p[0]) && b.useJade(owner, jadeBrotherhood) != nil {
			b.jadeShield(owner, target, jadeBrotherhood, jadeScale(owner.Config.MaxHP, j.p[1]), j.p[2])
		}
		if j := owner.jade(jadeRescue); j != nil && target.jades.rescueUntil <= b.elapsedMS && jadeCompare(hp, target.Config.MaxHP, j.p[0], 1000) <= 0 && b.useJade(owner, jadeRescue) != nil {
			target.jades.rescueUntil = skillReadyAt(b.elapsedMS, j.p[2])
			heal := jadeScale(b.unitAttack(owner), j.p[1])
			branch := owner.jade(jadeRestore)
			restored := branch != nil && jadeCompare(hp, target.Config.MaxHP, branch.p[0], 1000) <= 0
			if restored {
				heal += jadeScale(target.Config.MaxHP, branch.p[1])
			}
			b.jadeHeal(owner, target, jadeRescue, heal, true, nil)
			if restored {
				b.jadeNotice(owner, target, jadeRestore)
			}
			if branch := owner.jade(jadeShelter); branch != nil {
				b.jadeBuff(owner, target, jadeShelter, branch.p[0], branch.p[1], AttributeModifier{})
			}
		}
	}
}

// jadeCrossed 判断伤害是否令生命从阈值以上跌入阈值以下。
func jadeCrossed(target *unit, hp, amount, limit int64) bool {
	return jadeCompare(hp, target.Config.MaxHP, limit, 1000) < 0 && jadeCompare(hp+amount, target.Config.MaxHP, limit, 1000) >= 0
}

// jadeWatch 守望治疗后以实回数计算回龙附伤。
func (b *Battle) jadeWatch(owner *unit, j *jadeEffect) {
	if j == nil {
		return
	}
	target := b.jadeLowest(owner, nil)
	actual := b.jadeHeal(owner, target, jadeWatch, jadeScale(owner.Config.MaxHP, j.p[0]), true, nil)
	if branch := owner.jade(jadeScaleArmor); branch != nil {
		b.jadeBuff(owner, target, jadeScaleArmor, branch.p[1], 0, AttributeModifier{DefenseFlat: branch.p[0]})
	}
	if branch := owner.jade(jadeReturnDragon); branch != nil && actual > 0 {
		b.jadeBuff(owner, owner, jadeReturnDragon, branch.p[1], jadeScale(actual, branch.p[0]), AttributeModifier{})
	}
}
