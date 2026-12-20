package engine

import (
	"slices"
	"strconv"

	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
)

// jadeAura 挂在状态实例上，刷新、驱散和到期均沿用版本化时间线。
type jadeAura struct {
	id       int32
	owner    *unit
	value    int64 // 护盾余额、附伤数值、剩余暂缓量或记录的伤害。
	count    int64 // 剩余跳数、命中次数或抵消次数。
	next     int64 // 下次周期时间；毒叠层和灼烧转移保留原有节奏。
	shield   *jadeBarrier
	wound    *jadeWound
	mark     map[*unit]bool
	ruptured bool // 标记期内已满足破界，增援和队友死亡均不撤销。
	spread   bool
}

// jadeShared 同名增减益只刷新。需分别归属的毒、灼烧和印记按施加者区分。
func jadeShared(prev, next StatusInstance) bool {
	if j := next.Config.jade; j != nil {
		return j.id != jadePoison && j.id != jadeIgnite && j.id != jadeAbyss
	}
	return prev.PassiveID == next.PassiveID && (next.PassiveID == 1003 || next.PassiveID == 1008)
}

// aura 找到指定的魂玉状态，未指定来源时匹配任意来源。
func (u *unit) aura(id int32, owner *unit) *jadeAura {
	for _, s := range u.Statuses {
		if j := s.Config.jade; j != nil && j.id == id && (owner == nil || j.owner == owner) {
			return j
		}
	}
	return nil
}

// removeAura 以指针身份移除本次状态，避免误删已刷新的新实例。
func (b *Battle) removeAura(target *unit, j *jadeAura) {
	for _, s := range target.Statuses {
		if s.Config.jade == j && j != nil {
			b.removeStatus(target, s.InstanceID)
			return
		}
	}
}

// putAura 统一创建带来源的状态；周期最后一次在到期时处理。
func (b *Battle) putAura(target *unit, j *jadeAura, duration int64, kind pb.StatusType, mod AttributeModifier) {
	if target == nil || !target.alive() || duration <= 0 {
		return
	}
	cfg := StatusConfig{ID: "jade_" + strconv.Itoa(int(j.id)), Kind: kind, DurationMS: duration, Modifier: mod, jade: j}
	if kind == pb.StatusType_STATUS_TYPE_HOT || kind == pb.StatusType_STATUS_TYPE_DOT {
		cfg.IntervalMS = 1000
	}
	if err := b.applyStatusFrom(j.owner, target, "", cfg, &passiveReport{id: j.id}); err != nil {
		// 数值来自已校验的模式 5 配置；超出战斗时钟范围时仅取消该效果。
		b.emit(pb.BattleEventType_BATTLE_EVENT_TYPE_ACTION_CANCELLED, j.owner.Config.InstanceID, target.Config.InstanceID, "", cfg.ID, 0, target.HP, target.HP, eventInfo{Reason: pb.BattleEventReason_BATTLE_EVENT_REASON_EFFECT_ERROR}, nil)
	}
}

// jadeBuff 添加或刷新一次增益、减益或下一击效果。
func (b *Battle) jadeBuff(owner, target *unit, id int32, duration, value int64, mod AttributeModifier) {
	if target == nil {
		return
	}
	if old := target.aura(id, nil); old != nil && id == jadeGift {
		value = max(value, old.value)
	}
	b.putAura(target, &jadeAura{id: id, owner: owner, value: value}, duration, pb.StatusType_STATUS_TYPE_ATTRIBUTE_MODIFIER, mod)
}

// jadeControl 判断是否为可净化的控制类型。
func jadeControl(kind pb.StatusType) bool {
	return kind == pb.StatusType_STATUS_TYPE_STUN || kind == pb.StatusType_STATUS_TYPE_SILENCE
}

// jadeClean 先解眩晕，后解沉默，每次只解除一个控制。
func (b *Battle) jadeClean(target *unit) bool {
	for _, kind := range []pb.StatusType{pb.StatusType_STATUS_TYPE_STUN, pb.StatusType_STATUS_TYPE_SILENCE} {
		for _, s := range target.Statuses {
			if s.Config.Kind == kind {
				return b.removeStatus(target, s.InstanceID)
			}
		}
	}
	return false
}

// jadeEvade 只移除刚施加的控制。免疫期间的控制在状态写入前拦截。
func (b *Battle) jadeEvade(target *unit, statusID string) {
	if !b.jadeReady(target, jadeEvade) {
		return
	}
	for i := len(target.Statuses) - 1; i >= 0; i-- {
		s := target.Statuses[i]
		if s.Config.ID != statusID || !jadeControl(s.Config.Kind) {
			continue
		}
		j := b.useJade(target, jadeEvade)
		b.removeStatus(target, s.InstanceID)
		b.jadeBuff(target, target, jadeEvade, j.p[1], 0, AttributeModifier{SpeedFlat: j.p[0]})
		if branch := target.jade(jadeImmunity); branch != nil {
			b.jadeBuff(target, target, jadeImmunity, branch.p[0], 0, AttributeModifier{})
		}
		if branch := target.jade(jadeFeather); branch != nil {
			for _, ally := range b.jadeOrder(target, true, false, target) {
				if b.jadeClean(ally) {
					return
				}
			}
			b.jadeShield(target, target, jadeFeather, jadeScale(target.Config.MaxHP, branch.p[0]), branch.p[1])
		}
		return
	}
}

// jadeBeneficial 只将正属性、持续治疗、护盾和可用的强化纳入驱散池。
func jadeBeneficial(s StatusInstance) bool {
	m := s.Config.Modifier
	if m.AttackFlat > 0 || m.DefenseFlat > 0 || m.SpeedFlat > 0 || s.Config.Kind == pb.StatusType_STATUS_TYPE_HOT {
		return true
	}
	if j := s.Config.jade; j != nil {
		if j.shield != nil {
			return true
		}
		switch j.id {
		case jadeLeverage, jadeGift, jadeReplyShield, jadeBattleSong, jadeReturnDragon, jadeChargeStrike, jadeImmunity, jadeShelter, jadeClearTone:
			return true
		}
	}
	return false
}

// jadeSeal 驱散首个可移除增益，随后处理沉默或免疫分支。
func (b *Battle) jadeSeal(owner, target *unit) {
	if !target.alive() {
		return
	}
	j := b.useJade(owner, jadeSeal)
	if j == nil {
		return
	}
	dispelled := false
	for _, status := range target.Statuses {
		if !jadeBeneficial(status) {
			continue
		}
		dispelled = b.removeStatus(target, status.InstanceID)
		if status.PassiveID == jadePulse {
			b.removeAura(target, target.aura(jadeChargeStrike, nil))
		}
		if aura := status.Config.jade; aura != nil && aura.shield != nil {
			b.jadeShieldEnd(target, aura, false)
		}
		break
	}
	immune := target.aura(jadeImmunity, nil) != nil
	curse := owner.jade(jadeCurse)
	if !dispelled || curse != nil {
		duration := j.p[0]
		if dispelled {
			duration = curse.p[0]
		}
		b.putAura(target, &jadeAura{owner: owner, id: jadeSeal}, duration, pb.StatusType_STATUS_TYPE_SILENCE, AttributeModifier{})
		if dispelled && !immune {
			b.jadeNotice(owner, target, jadeCurse)
		}
	} else {
		b.jadeNotice(owner, target, jadeSeal)
	}
	if branch := owner.jade(jadeAcupoint); branch != nil && (dispelled || immune) {
		b.jadeBuff(owner, target, jadeAcupoint, branch.p[1], 0, AttributeModifier{AttackFlat: -branch.p[0]})
	}
}

// jadeTick 对持续伤害、持续治疗和暂缓扣血各执行一次，均不重新触发攻击积攒。
func (b *Battle) jadeTick(target *unit, s StatusInstance) {
	j := s.Config.jade
	owner := j.owner
	j.next = b.elapsedMS + 1000
	switch j.id {
	case jadeRegulate, jadePetals:
		b.jadeHeal(owner, target, j.id, j.value, false, &s)
	case jadeDeferWound:
		b.jadeWoundTick(target, j, &s)
	case jadeIgnite, jadePoison:
		amount := b.jadeBase(owner, target, j.value)
		b.jadeHurt(owner, target, j.id, amount, false, &s)
		if ember := owner.jade(jadeEmber); ember != nil && target.alive() && owner.alive() {
			if owner.jades.ticks == nil {
				owner.jades.ticks = make(map[*unit]int64)
			}
			count := min(ember.p[0], owner.jades.ticks[target]+1)
			if count >= ember.p[0] && b.useJade(owner, jadeEmber) != nil {
				count = 0
				b.jadeAttack(owner, target, jadeEmber, ember.p[1], true)
			}
			owner.jades.ticks[target] = count
		}
	}
}

// jadeExpired 在自然到期时结算护盾与印记，提前移除不重复执行。
func (b *Battle) jadeExpired(target *unit, j *jadeAura) {
	if j.shield != nil {
		b.jadeShieldEnd(target, j, false)
	}
	if j.id == jadeAbyss {
		b.jadeSettleMark(target, j, false)
	}
}

// jadeDeath 只处理死者持有的未结算状态，提前摘除以防连锁死亡重复触发。
func (b *Battle) jadeDeath(target *unit) {
	for _, s := range slices.Clone(target.Statuses) {
		j := s.Config.jade
		if j == nil {
			continue
		}
		switch j.id {
		case jadeAbyss:
			b.removeAura(target, j)
			if j.owner.jade(jadeDevour) != nil {
				b.jadeSettleMark(target, j, true)
			}
		case jadeIgnite:
			if j.spread || s.ExpireMs <= b.elapsedMS {
				continue
			}
			branch := j.owner.jade(jadeSpread)
			if branch == nil {
				continue
			}
			b.removeAura(target, j)
			left := branch.p[0] + b.extraCount(branch.extraChance)
			for _, enemy := range b.jadeOrder(j.owner, false, false, nil) {
				if enemy.aura(jadeIgnite, nil) != nil {
					continue
				}
				transferred := *j
				transferred.spread = true
				b.putAura(enemy, &transferred, s.ExpireMs-b.elapsedMS, pb.StatusType_STATUS_TYPE_DOT, AttributeModifier{})
				b.jadeNotice(j.owner, enemy, jadeSpread)
				left--
				if left == 0 {
					break
				}
			}
		}
	}
}
