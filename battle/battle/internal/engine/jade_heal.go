package engine

import (
	"sort"

	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
)

type jadeHealing struct {
	target *unit
	amount int64
}

// jadeHealingAmount 合并清商与腐髓，多个满层毒源只扣一次治疗。
func (b *Battle) jadeHealingAmount(target *unit, raw int64) int64 {
	scale := int64(1000)
	if j := target.aura(jadeClearTone, nil); j != nil {
		scale += j.value
	}
	for _, s := range target.Statuses {
		j := s.Config.jade
		if j == nil || j.id != jadePoison {
			continue
		}
		if branch := j.owner.jade(jadeMarrow); branch != nil && j.count >= j.owner.jade(jadePoison).p[0] {
			scale -= branch.p[0]
			break
		}
	}
	return jadeScale(raw, scale)
}

// jadeHeal 施加单次治疗，持续治疗、分春和相濡不再次触发治疗联动。
func (b *Battle) jadeHeal(owner, target *unit, id int32, amount int64, direct bool, status *StatusInstance) int64 {
	if target == nil || !target.alive() || amount <= 0 {
		return 0
	}
	before := target.HP
	amount = min(target.Config.MaxHP-before, b.jadeHealingAmount(target, amount))
	target.HP += amount
	report := b.emit(pb.BattleEventType_BATTLE_EVENT_TYPE_HEAL, owner.Config.InstanceID, target.Config.InstanceID, "", "", amount, before, target.HP, eventInfo{EffectType: pb.EffectType_EFFECT_TYPE_HEAL}, nil)
	if id > 0 || status != nil {
		b.jadeReport(report, id, status)
	}
	if amount > 0 {
		b.notifyHeal(owner, target, "", report.StatusId, amount)
		if status == nil {
			b.jadeAvertWound(target)
		}
		if direct {
			b.jadeHealingLinks(owner, []jadeHealing{{target, amount}})
		}
	}
	return amount
}

// jadeAvertWound 每次实际直接治疗只抵消尚未扣除的部分。
func (b *Battle) jadeAvertWound(target *unit) {
	j := target.aura(jadeDeferWound, nil)
	if j == nil {
		return
	}
	if branch := target.jade(jadeAvert); branch != nil && j.wound.cancelled < branch.p[1] {
		j.value -= jadeScale(j.value, branch.p[0])
		j.wound.cancelled++
		b.jadeNotice(target, target, jadeAvert)
	}
}

// jadeDirectHeal 收集原技能群疗，原有被动直接治疗则当次结算。
func (b *Battle) jadeDirectHeal(owner, target *unit, amount int64, hit *strike) {
	b.jadeAvertWound(target)
	healed := jadeHealing{target, amount}
	if hit != nil && hit.heals != nil {
		*hit.heals = append(*hit.heals, healed)
	} else {
		b.jadeHealingLinks(owner, []jadeHealing{healed})
	}
}

// jadeGroupHeal 对每个目标按当前受疗效果结算一次，最后统一处理群疗联动。
func (b *Battle) jadeGroupHeal(owner *unit, targets []*unit, id int32, amount int64) bool {
	var healed []jadeHealing
	for _, target := range targets {
		if actual := b.jadeHeal(owner, target, id, amount, false, nil); actual > 0 {
			healed = append(healed, jadeHealing{target, actual})
		}
	}
	b.jadeHealingLinks(owner, healed)
	return len(healed) > 0
}

// jadeHealingLinks 按实回量和站位选择每一种联动的首个符合者。
func (b *Battle) jadeHealingLinks(owner *unit, healed []jadeHealing) {
	if len(healed) == 0 {
		return
	}
	sort.SliceStable(healed, func(i, j int) bool {
		if healed[i].amount != healed[j].amount {
			return healed[i].amount > healed[j].amount
		}
		return unitLess(healed[i].target, healed[j].target)
	})
	splitChosen := false
	for _, h := range healed {
		u := h.target
		if !u.alive() || u.Config.Team != owner.Config.Team || h.amount <= 0 {
			continue
		}
		if b.jadeReady(owner, jadeCleanse) && b.jadeClean(u) {
			b.useJade(owner, jadeCleanse)
			b.jadeNotice(owner, u, jadeCleanse)
		}
		if u == owner {
			continue
		}
		if j := b.useJade(owner, jadeGift); j != nil {
			amount := min(jadeScale(h.amount, j.p[0]), jadeScale(b.unitAttack(owner), j.p[2]))
			b.jadeBuff(owner, u, jadeGift, j.p[1], amount, AttributeModifier{})
		}
		if !splitChosen && b.jadeReady(owner, jadeSplit) {
			splitChosen = true
			j := owner.jade(jadeSplit)
			target := b.jadeLowest(owner, u)
			if target != nil && target.HP < target.Config.MaxHP && b.jadeHeal(owner, target, jadeSplit, jadeScale(h.amount, j.p[0]), false, nil) > 0 {
				b.useJade(owner, jadeSplit)
			}
		}
	}
}

// jadeCritical 响应队友或单人自身的实际暴击，溢出部分只能发生一次护盾转换。
func (b *Battle) jadeCritical(actor *unit) {
	solo := b.jadeSolo(actor)
	for _, owner := range b.jadeOrder(actor, true, false, nil) {
		if (actor == owner) != solo {
			continue
		}
		j := b.useJade(owner, jadeNectar)
		if j == nil {
			continue
		}
		target := b.jadeLowest(owner, nil)
		atk := b.unitAttack(owner)
		raw := jadeScale(atk, j.p[0])
		adjusted := b.jadeHealingAmount(target, raw)
		actual := b.jadeHeal(owner, target, jadeNectar, raw, true, nil)
		if branch := owner.jade(jadeMutual); branch != nil {
			percent := branch.p[0]
			if actor == target {
				percent = branch.p[1]
			}
			b.jadeHeal(owner, actor, jadeMutual, jadeScale(atk, percent), false, nil)
		}
		if branch := owner.jade(jadeOverflow); branch != nil && adjusted > actual {
			amount := min(jadeScale(adjusted-actual, branch.p[0]), jadeScale(target.Config.MaxHP, branch.p[1]))
			b.jadeShield(owner, target, jadeOverflow, amount, branch.p[2])
		}
	}
}

// jadePulseOnHeal 依据受疗人而非治疗来源响应实际回血，持续治疗也能触发。
func (b *Battle) jadePulseOnHeal(target *unit) {
	solo := b.jadeSolo(target)
	for _, owner := range b.jadeOrder(target, true, false, nil) {
		if (target == owner) == solo {
			b.jadePulse(owner, target, b.useJade(owner, jadePulse))
		}
	}
}

// jadePulse 施加振脉，奔袭等待下一次普攻，狼群按当前队伍人数生效。
func (b *Battle) jadePulse(owner, target *unit, j *jadeEffect) {
	if j == nil {
		return
	}
	b.jadeBuff(owner, owner, jadePulse, j.p[2], 0, AttributeModifier{AttackFlat: j.p[0], SpeedFlat: j.p[1]})
	if branch := owner.jade(jadeChargeStrike); branch != nil {
		b.jadeBuff(owner, owner, jadeChargeStrike, j.p[2], branch.p[0], AttributeModifier{})
	}
	if branch := owner.jade(jadePack); branch != nil {
		speed := branch.p[0]
		if target == owner {
			speed = branch.p[2]
		}
		b.jadeBuff(owner, target, jadePack, branch.p[1], 0, AttributeModifier{SpeedFlat: speed})
	}
}

// jadeInjured 选不超过上限的受伤友方。
func (b *Battle) jadeInjured(owner *unit, limit int64) []*unit {
	var out []*unit
	for _, u := range b.jadeOrder(owner, true, true, nil) {
		if u.HP >= u.Config.MaxHP || int64(len(out)) >= limit {
			break
		}
		out = append(out, u)
	}
	return out
}

// jadeSpring 每次有效出手只计一次，花雨在直接治疗后选取受伤队友。
func (b *Battle) jadeSpring(owner *unit) {
	j := b.countJade(owner, jadeSpring, 0)
	if j == nil {
		return
	}
	target := b.jadeLowest(owner, nil)
	percent := j.p[1]
	if branch := owner.jade(jadeLotus); branch != nil && target.jadeLow(branch.p[0]) {
		percent = branch.p[1]
	}
	b.jadeHeal(owner, target, jadeSpring, jadeScale(b.unitAttack(owner), percent), true, nil)
	if percent != j.p[1] {
		b.jadeNotice(owner, target, jadeLotus)
	}
	if branch := owner.jade(jadePetals); branch != nil {
		for _, u := range b.jadeInjured(owner, branch.p[0]) {
			b.putAura(u, &jadeAura{id: jadePetals, owner: owner, value: jadeScale(b.unitAttack(owner), branch.p[1])}, branch.p[2]*1000, pb.StatusType_STATUS_TYPE_HOT, AttributeModifier{})
		}
	}
}

// jadeElement 接收自身或队友的核心完成事件，充能不主动引爆，春雷只消耗一次冰雷配对。
func (b *Battle) jadeElement(actor *unit, id int32) {
	if !actor.alive() {
		return
	}
	if id == 1001 {
		if b.jadeReady(actor, jadeMelt) {
			j := actor.jade(jadeMelt)
			target := b.jadeLowest(actor, nil)
			if target != nil && target.HP < target.Config.MaxHP && b.jadeHeal(actor, target, jadeMelt, jadeScale(b.unitAttack(actor), j.p[0]), true, nil) > 0 {
				b.useJade(actor, jadeMelt)
			}
		}
		for _, ally := range b.jadeOrder(actor, true, false, actor) {
			for _, core := range ally.Config.PassiveCharges {
				if core.PassiveID != 1002 {
					continue
				}
				if j := ally.jade(jadeSpringThunder); j != nil {
					ally.jades.springUntil = skillReadyAt(b.elapsedMS, j.p[0])
				}
				current := ally.getCharge(core.Kind)
				if current < core.Condition.Threshold {
					if j := b.useJade(ally, jadeDrawThunder); j != nil {
						ally.setCharge(core.Kind, min(core.Condition.Threshold, current+j.p[0]))
						b.jadeNotice(ally, ally, jadeDrawThunder)
					}
				}
			}
		}
	} else if id == 1002 {
		for _, ally := range b.jadeOrder(actor, true, false, actor) {
			if j := b.useJade(ally, jadeThunderArmor); j != nil {
				b.jadeBuff(ally, b.jadeLowest(ally, nil), jadeThunderArmor, j.p[1], 0, AttributeModifier{DefenseFlat: j.p[0]})
			}
		}
		if actor.jades.springUntil > 0 && b.elapsedMS <= actor.jades.springUntil {
			if b.jadeReady(actor, jadeSpringThunder) {
				j := actor.jade(jadeSpringThunder)
				if b.jadeGroupHeal(actor, b.jadeInjured(actor, j.p[1]), jadeSpringThunder, jadeScale(b.unitAttack(actor), j.p[2])) {
					b.useJade(actor, jadeSpringThunder)
					actor.jades.springUntil = 0
				}
			}
		}
	}
}
