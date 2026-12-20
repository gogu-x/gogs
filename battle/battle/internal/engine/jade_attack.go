package engine

import (
	"slices"

	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
)

// jadeReport 统一标注魂玉的直接事件和持续事件，周期内不重复弹出提示。
func (b *Battle) jadeReport(report *pb.BattleEvent, id int32, s *StatusInstance) {
	if s != nil {
		report.StatusId = s.Config.ID
		report.StatusType = s.Config.Kind
		setStatusEvent(report, *s)
		return
	}
	report.PassiveId = id
	b.jadePrompt(report, id)
}

// jadePrompt 同一出手的群体伤害、群疗和附加状态只提示一次，保留每条记录的来源。
func (b *Battle) jadePrompt(report *pb.BattleEvent, id int32) {
	if report == nil || slices.Contains(report.TriggeredPassiveIds, id) {
		return
	}
	if report.Action != 0 {
		for i := int(report.Sequence) - 2; i >= 0; i-- {
			previous := b.events[i]
			if previous.Action != report.Action || previous.ElapsedMs != report.ElapsedMs {
				break
			}
			if previous.ActorId == report.ActorId && slices.Contains(previous.TriggeredPassiveIds, id) {
				return
			}
		}
	}
	report.TriggeredPassiveIds = append(report.TriggeredPassiveIds, id)
}

// jadeNotice 纯强化优先附在持有者的本次效果上，队友响应没有独立伤害时记录瞬时效果。
func (b *Battle) jadeNotice(owner, target *unit, id int32) {
	for i := len(b.events) - 1; i >= b.emitted; i-- {
		e := b.events[i]
		if e.Action != b.action || e.ElapsedMs != b.elapsedMS {
			break
		}
		if e.ActorId == owner.Config.InstanceID && e.TargetId == target.Config.InstanceID && e.Type != pb.BattleEventType_BATTLE_EVENT_TYPE_STATUS_REMOVED {
			b.jadePrompt(e, id)
			return
		}
	}
	report := b.emit(pb.BattleEventType_BATTLE_EVENT_TYPE_STATUS_APPLIED, owner.Config.InstanceID, target.Config.InstanceID, "", "", 0, target.HP, target.HP, eventInfo{EffectType: pb.EffectType_EFFECT_TYPE_APPLY_STATUS, StatusType: pb.StatusType_STATUS_TYPE_ATTRIBUTE_MODIFIER}, nil)
	b.jadeReport(report, id, nil)
}

// jadeBase 计算攻防差的千分比伤害，基础差值及最终伤害保底为一。
func (b *Battle) jadeBase(actor, target *unit, coefficient int64) int64 {
	return max(1, jadeScale(max(1, b.unitAttack(actor)-b.unitDefense(target)), coefficient))
}

// jadeAttack 对追加攻击单独判定浮动和暴击。剑影只允许浮动。
func (b *Battle) jadeAttack(actor, target *unit, id int32, coefficient int64, crit bool) {
	if !actor.alive() || !target.alive() {
		return
	}
	ctx := EffectContext{Rules: b.setup.Rules, RNG: b.rng}
	if !crit {
		ctx.Rules.CritChancePermille = 0
	}
	amount, critical := ctx.RollDamage(b.jadeBase(actor, target, coefficient))
	b.jadeHurt(actor, target, id, amount, critical, nil)
}

// jadeHurt 派发衍生伤害，仅记录实际扣血，不产生新的原技能命中、救援或印记计数。
func (b *Battle) jadeHurt(actor, target *unit, id int32, amount int64, critical bool, s *StatusInstance) {
	if !target.alive() || amount <= 0 {
		return
	}
	var broken []*jadeAura
	if id != jadeDeferWound {
		amount = actor.damageAgainst(target, amount, pb.EffectType_EFFECT_TYPE_UNSPECIFIED)
		amount, broken = b.jadeAbsorb(actor, target, amount)
	}
	before := target.HP
	amount = min(amount, before)
	target.HP -= amount
	report := b.emit(pb.BattleEventType_BATTLE_EVENT_TYPE_DAMAGE, actor.Config.InstanceID, target.Config.InstanceID, "", "", amount, before, target.HP, eventInfo{EffectType: pb.EffectType_EFFECT_TYPE_DAMAGE, Critical: critical}, nil)
	b.jadeReport(report, id, s)
	b.notifyDamage(actor, target, "", report.StatusId, amount, critical)
	for _, shield := range broken {
		b.jadeShieldEnd(target, shield, true)
	}
}

// jadeBasic 每次普攻只按首个实际受伤目标推进连续计数、队友配合、追击及分支。
func (b *Battle) jadeBasic(owner, target *unit, hit strike) {
	if owner.jades.lastTarget != target {
		for _, id := range []int32{jadeBreakLine, jadePartnerShot} {
			if j := owner.jade(id); j != nil {
				j.count = 0
			}
		}
		owner.jades.lastTarget = target
	}
	if j := owner.jade(jadeDoubleEdge); j != nil {
		if hit.critical {
			j.count = 0
		} else {
			j.count = min(j.count+1, j.p[0])
		}
		if hit.forced {
			if branch := owner.jade(jadeBloodBlade); branch != nil {
				b.jadeHeal(owner, owner, jadeBloodBlade, min(jadeScale(hit.actual, branch.p[0]), jadeScale(owner.Config.MaxHP, branch.p[1])), true, nil)
			}
			if branch := owner.jade(jadeSwordShadow); branch != nil {
				b.jadeAttack(owner, target, jadeSwordShadow, branch.p[0], false)
			}
		}
	}
	b.jadeBreak(owner, target, hit.counter)
	b.jadePartner(owner, target)
	b.jadeMoonAttack(owner, target)
	if target.alive() && owner.alive() {
		b.jadeDotAttack(owner, target)
		if b.jadeReady(owner, jadeExploit) {
			for _, s := range target.Statuses {
				if jadeControl(s.Config.Kind) || s.Config.Modifier.DefenseFlat < 0 {
					j := b.useJade(owner, jadeExploit)
					b.jadeAttack(owner, target, jadeExploit, j.p[0], true)
					break
				}
			}
		}
		if j := owner.jade(jadeExecute); j != nil && target.alive() && target.jadeLow(j.p[0]) && b.useJade(owner, jadeExecute) != nil {
			b.jadeAttack(owner, target, jadeExecute, j.p[1], true)
		}
	}
}

// jadeFollowups 只结算本次出手前已经存在的下一击效果，避免本次回血或破盾立刻消耗附伤。
func (b *Battle) jadeFollowups(actor, target *unit, bonuses []*jadeAura) {
	for _, a := range bonuses {
		if actor.aura(a.id, nil) == a {
			b.removeAura(actor, a)
		}
		switch a.id {
		case jadeGift, jadeReturnDragon:
			b.jadeHurt(actor, target, a.id, a.value, false, nil)
		default:
			b.jadeAttack(actor, target, a.id, a.value, true)
		}
	}
}

// jadeBreak 反击直接满足条件，普通连击按同一目标独立计数。
func (b *Battle) jadeBreak(owner, target *unit, counter bool) {
	var j *jadeEffect
	if counter {
		j = b.useJade(owner, jadeBreakLine)
	} else {
		j = b.countJade(owner, jadeBreakLine, 0)
	}
	if j == nil {
		return
	}
	value, duration := j.p[1], j.p[2]
	if branch := owner.jade(jadeRend); branch != nil {
		value, duration = branch.p[0], branch.p[1]
	}
	mod := AttributeModifier{DefenseFlat: -value}
	b.jadeBuff(owner, target, jadeBreakLine, duration, 0, mod)
	if owner.jade(jadeRend) != nil && target.alive() {
		b.jadeNotice(owner, target, jadeRend)
	}
	if branch := owner.jade(jadeClearPath); branch != nil {
		limit := branch.p[0] + b.extraCount(branch.extraChance)
		for i, enemy := range b.jadeOrder(owner, false, false, target) {
			if int64(i) >= limit {
				break
			}
			b.jadeBuff(owner, enemy, jadeBreakLine, duration, 0, mod)
			b.jadeNotice(owner, enemy, jadeClearPath)
		}
	}
}

// jadePartner 每次跟打仅消费目标上的一次队友普攻机会，自己本次命中仍可供队友接续。
func (b *Battle) jadePartner(owner, target *unit) {
	for _, ally := range b.jadeOrder(owner, true, false, owner) {
		if j := ally.jade(jadePartnerShot); j != nil {
			if ally.jades.partner == nil {
				ally.jades.partner = make(map[*unit]int64)
			}
			ally.jades.partner[target] = skillReadyAt(b.elapsedMS, j.p[0])
		}
	}
	var j *jadeEffect
	if b.jadeSolo(owner) {
		j = b.countJade(owner, jadePartnerShot, 2)
	} else if until, ok := owner.jades.partner[target]; ok && until >= b.elapsedMS {
		j = b.useJade(owner, jadePartnerShot)
		if j != nil {
			delete(owner.jades.partner, target)
		}
	}
	if j == nil {
		return
	}
	coefficient := j.p[1]
	if branch := owner.jade(jadePierce); branch != nil {
		coefficient = branch.p[0]
	}
	b.jadeAttack(owner, target, jadePartnerShot, coefficient, true)
	if owner.jade(jadePierce) != nil {
		b.jadeNotice(owner, target, jadePierce)
	}
	if branch := owner.jade(jadeScatter); branch != nil {
		for i, enemy := range b.jadeOrder(owner, false, false, target) {
			if int64(i) >= branch.p[0] {
				break
			}
			b.jadeAttack(owner, enemy, jadeScatter, branch.p[1], true)
		}
	}
}

// jadeMoonAttack 首击保留普攻目标，缺月只改变后续弹射顺序与残血倍率。
func (b *Battle) jadeMoonAttack(owner, target *unit) {
	j := b.countJade(owner, jadeMoon, 0)
	if j == nil {
		return
	}
	crescent := owner.jade(jadeCrescent)
	targets := append([]*unit{target}, b.jadeOrder(owner, false, crescent != nil, target)...)
	for i, u := range targets {
		if i+1 >= len(j.p) {
			break
		}
		coefficient := j.p[i+1]
		enhanced := crescent != nil && jadeCompare(u.HP, u.Config.MaxHP, crescent.p[0], 1000) < 0
		if enhanced {
			coefficient = jadeScale(coefficient, crescent.p[1])
		}
		b.jadeAttack(owner, u, jadeMoon, coefficient, true)
		if enhanced {
			b.jadeNotice(owner, u, jadeCrescent)
		}
	}
	if branch := owner.jade(jadeReturnMoon); branch != nil {
		b.jadeAttack(owner, target, jadeReturnMoon, branch.p[0], true)
	}
}

// jadeDotAttack 消耗自己的灼烧或满层毒；毒叠层保留下一跳时刻，防止高速普攻无限推迟跳伤。
func (b *Battle) jadeDotAttack(owner, target *unit) {
	if b.jadeReady(owner, jadeDetonate) && owner.jade(jadeIgnite) != nil {
		for _, s := range target.Statuses {
			j := s.Config.jade
			if j == nil || j.owner != owner || j.id != jadeIgnite {
				continue
			}
			branch := b.useJade(owner, jadeDetonate)
			remaining := max(0, (s.ExpireMs-j.next+1000)/1000)
			b.removeAura(target, j)
			b.jadeHurt(owner, target, jadeDetonate, remaining*b.jadeBase(owner, target, j.value)+b.jadeBase(owner, target, branch.p[0]), false, nil)
			break
		}
	}
	j := owner.jade(jadePoison)
	if j == nil || !target.alive() || !owner.alive() {
		return
	}
	next := &jadeAura{owner: owner, id: jadePoison, count: 1}
	if prev := target.aura(jadePoison, owner); prev != nil {
		if prev.count >= j.p[0] {
			if branch := b.useJade(owner, jadeVenomBurst); branch != nil {
				b.removeAura(target, prev)
				b.jadeAttack(owner, target, jadeVenomBurst, branch.p[0], true)
				return
			}
		}
		next.count = min(prev.count+1, j.p[0])
		next.next = prev.next
	}
	next.value = next.count * j.p[1]
	b.putAura(target, next, j.p[2]*1000, pb.StatusType_STATUS_TYPE_DOT, AttributeModifier{})
	if next.count == j.p[0] && owner.jade(jadeMarrow) != nil {
		b.jadeNotice(owner, target, jadeMarrow)
	}
}

// jadeSettleMark 结算归墟，吞星转移先增伤后封顶，不会重新计入其他标记。
func (b *Battle) jadeSettleMark(target *unit, a *jadeAura, transfer bool) {
	owner := a.owner
	j := owner.jade(jadeAbyss)
	if j == nil || !owner.alive() {
		return
	}
	coefficient := j.p[2]
	if a.ruptured {
		coefficient = owner.jade(jadeRupture).p[1]
	}
	amount := jadeScale(a.value, j.p[1])
	if transfer {
		candidates := b.jadeOrder(owner, false, true, nil)
		if len(candidates) == 0 {
			return
		}
		target = candidates[0]
		amount = jadeScale(amount, 1000+owner.jade(jadeDevour).p[0])
	}
	b.jadeHurt(owner, target, jadeAbyss, min(amount, jadeScale(b.unitAttack(owner), coefficient)), false, nil)
	if transfer {
		b.jadeNotice(owner, target, jadeDevour)
	}
	if coefficient != j.p[2] {
		b.jadeNotice(owner, target, jadeRupture)
	}
}
