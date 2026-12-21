package attribute

import "github.com/gogu-x/gogs/battle/battle/internal/skill"

// DebuffDefense 对目标施加减防，并在前后派发联动允许修正与扩散。
type DebuffDefense struct{}

// Apply 执行减防并触发前后联动。
func (DebuffDefense) Apply(c skill.Context) {
	c.SetAmount(c.Params()[0])
	c.SetDuration(c.Params()[1])
	enhanced := c.Emit(skill.EventBeforeEffect)
	c.Buff(c.TargetUnit(), c.GetDuration(), skill.AttributeModifier{DefenseFlat: -c.GetAmount()})
	if enhanced != 0 && c.TargetUnit() != nil && c.TargetUnit().Alive() {
		c.NoticeAs(c.TargetUnit(), enhanced)
	}
	c.Emit(skill.EventAfterEffect)
}

// SpreadDefenseDebuff 将来源减防按站位扩散给其他敌人。
type SpreadDefenseDebuff struct{}

// Apply 对除当前目标外的限定数量敌人施加同源减防。
func (SpreadDefenseDebuff) Apply(c skill.Context) {
	limit := c.Params()[0] + c.Extra()
	mod := skill.AttributeModifier{DefenseFlat: -c.GetAmount()}
	for i, enemy := range c.Enemies(c.TargetUnit(), false) {
		if int64(i) >= limit {
			break
		}
		c.BuffAs(enemy, c.GetSourceID(), c.GetDuration(), mod)
		c.Notice(enemy)
	}
}

// BuffOwner 为持有者施加属性增益（支持攻速双加或先解控再加速）。
type BuffOwner struct {
	RemoveControl bool // true 表示先移除当前控制状态再加速。
	WithAttack    bool // true 表示 P[0]=攻、P[1]=速、P[2]=时长，否则 P[0]=速、P[1]=时长。
}

// Apply 为持有者施加属性增益并派发 EventAfterEffect。
func (b BuffOwner) Apply(c skill.Context) {
	if b.RemoveControl {
		c.RemoveControl()
	}
	if b.WithAttack {
		c.SetDuration(c.Params()[2])
		c.Buff(c.OwnerUnit(), c.GetDuration(), skill.AttributeModifier{AttackFlat: c.Params()[0], SpeedFlat: c.Params()[1]})
	} else {
		c.Buff(c.OwnerUnit(), c.Params()[1], skill.AttributeModifier{SpeedFlat: c.Params()[0]})
	}
	c.Emit(skill.EventAfterEffect)
}

// BuffTargetSpeed 为目标施加加速，目标为持有者自身时可改用 P[2]。
type BuffTargetSpeed struct{}

// Apply 为目标施加加速状态。
func (BuffTargetSpeed) Apply(c skill.Context) {
	speed := c.Params()[0]
	if c.TargetUnit() == c.OwnerUnit() {
		speed = c.Params()[2]
	}
	c.Buff(c.TargetUnit(), c.Params()[1], skill.AttributeModifier{SpeedFlat: speed})
}
