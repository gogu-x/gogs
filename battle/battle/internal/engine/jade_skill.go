package engine

import pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"

type jadeCast struct {
	actor *unit
	skill string
	until int64
}

// jadeAfterAction 同一行动内先处理主动技能命中，再处理出手次数和施法联动。
func (b *Battle) jadeAfterAction(action *battleAction, hits []*unit) {
	owner := action.Actor
	if len(hits) > 0 {
		if !action.Basic {
			b.jadeSeal(owner, hits[0])
			if j := b.useJade(owner, jadeIgnite); j != nil {
				for i, u := range hits {
					if int64(i) >= j.p[0] {
						break
					}
					b.putAura(u, &jadeAura{owner: owner, id: jadeIgnite, value: j.p[1]}, j.p[2]*1000, pb.StatusType_STATUS_TYPE_DOT, AttributeModifier{})
				}
			}
		}
		b.jadeSpring(owner)
		if b.jadeSolo(owner) {
			b.jadePulse(owner, owner, b.countJade(owner, jadePulse, 3))
		}
	}
	if action.Basic || !owner.alive() {
		return
	}
	if j := b.useJade(owner, jadeRegulate); j != nil {
		b.putAura(owner, &jadeAura{owner: owner, id: jadeRegulate, value: jadeScale(owner.Config.MaxHP, j.p[0])}, j.p[1]*1000, pb.StatusType_STATUS_TYPE_HOT, AttributeModifier{})
	}
	b.jadeInsight(owner, action.Skill)
	for _, ally := range b.jadeOrder(owner, true, false, nil) {
		if j := ally.jade(jadeHarmony); j != nil {
			b.jadePair(ally, owner, action.Skill.ID, j)
		}
	}
}

// jadePair 匹配不同主动技能并消费一对事件，双人必须恰有一方为持有者。
func (b *Battle) jadePair(owner, actor *unit, skill string, j *jadeEffect) {
	solo := b.jadeSolo(owner)
	pending := owner.jades.harmony
	kept := pending[:0]
	var partner *unit
	for _, cast := range pending {
		if cast.until < b.elapsedMS || !cast.actor.alive() {
			continue
		}
		compatible := solo && cast.actor == owner || !solo && (actor == owner) != (cast.actor == owner)
		if partner == nil && compatible && skill != cast.skill && b.jadeReady(owner, jadeHarmony) {
			partner = cast.actor
			continue
		}
		if cast.actor != actor || cast.skill != skill {
			kept = append(kept, cast)
		}
	}
	if partner == nil {
		owner.jades.harmony = append(kept, jadeCast{actor: actor, skill: skill, until: skillReadyAt(b.elapsedMS, j.p[0])})
		return
	}
	owner.jades.harmony = kept
	b.useJade(owner, jadeHarmony)
	targets := []*unit{actor}
	if partner != actor {
		targets = append(targets, partner)
	}
	b.jadeGroupHeal(owner, targets, jadeHarmony, jadeScale(b.unitAttack(owner), j.p[1]))
	for _, target := range targets {
		if branch := owner.jade(jadeClearTone); branch != nil {
			b.jadeBuff(owner, target, jadeClearTone, branch.p[0], branch.p[1], AttributeModifier{})
		}
		if branch := owner.jade(jadeBattleSong); branch != nil {
			b.jadeBuff(owner, target, jadeBattleSong, branch.p[1], branch.p[0], AttributeModifier{})
		}
	}
}

// jadeLongest 从主动技能中选剩余冷却最长者，平局沿用携带顺序。
func (b *Battle) jadeLongest(owner *unit, except string) (string, int64) {
	id, ready := "", b.elapsedMS
	for _, skill := range owner.Config.ActiveSkills {
		if skill.ID != except && owner.skillReadyMS[skill.ID] > ready {
			id, ready = skill.ID, owner.skillReadyMS[skill.ID]
		}
	}
	return id, ready
}

// jadeShorten 缩短主动技能的单独冷却，并给客户端下发新控制快照。
func (b *Battle) jadeShorten(owner, target *unit, skill string, duration int64, id int32) {
	target.skillReadyMS[skill] = max(b.elapsedMS, target.skillReadyMS[skill]-duration)
	report := b.emit(pb.BattleEventType_BATTLE_EVENT_TYPE_STATUS_APPLIED, owner.Config.InstanceID, target.Config.InstanceID, skill, "jade_cooldown", 0, target.HP, target.HP, eventInfo{EffectType: pb.EffectType_EFFECT_TYPE_APPLY_STATUS, StatusType: pb.StatusType_STATUS_TYPE_ATTRIBUTE_MODIFIER}, nil)
	report.SkillReadyMs = target.skillReadyMS[skill]
	report.UpdatedControl = b.control(target)
	b.jadeReport(report, id, nil)
}

// jadeInsight 留存达标机会，直到有另一个可缩减的主动技能。
func (b *Battle) jadeInsight(owner *unit, skill SkillConfig) {
	j := owner.jade(jadeInsight)
	if j == nil {
		return
	}
	j.count = min(j.count+1, j.p[0])
	if j.count < j.p[0] {
		return
	}
	id, _ := b.jadeLongest(owner, skill.ID)
	if id == "" || b.useJade(owner, jadeInsight) == nil {
		return
	}
	duration := j.p[1]
	if branch := owner.jade(jadeRotation); branch != nil {
		for _, effect := range skill.Effects {
			if effect.Kind == pb.EffectType_EFFECT_TYPE_HEAL {
				duration = branch.p[0]
				break
			}
		}
	}
	if branch := owner.jade(jadeShift); branch != nil {
		if b.jadeSolo(owner) {
			duration += branch.p[1]
		} else {
			var chosen *unit
			var other string
			best := b.elapsedMS
			for _, ally := range b.jadeOrder(owner, true, false, owner) {
				if candidate, ready := b.jadeLongest(ally, ""); ready > best {
					chosen, other, best = ally, candidate, ready
				}
			}
			if chosen != nil {
				b.jadeShorten(owner, chosen, other, branch.p[0], jadeShift)
			}
		}
	}
	b.jadeShorten(owner, owner, id, duration, jadeInsight)
	if owner.jade(jadeRotation) != nil && duration != j.p[1] {
		b.jadeNotice(owner, owner, jadeRotation)
	}
	if owner.jade(jadeShift) != nil && b.jadeSolo(owner) {
		b.jadeNotice(owner, owner, jadeShift)
	}
}
