// Package shield 提供统一的护盾授予、护盾反伤与解控补盾效果行为。
package shield

import "github.com/gogu-x/gogs/battle/battle/internal/skill"

// Grant 实现参数化的护盾施加行为。
type Grant struct {
	FromEventAmount bool // true 表示按事件值 P[0]‰（受目标最大生命 P[1]‰ 限制），否则按持有者最大生命 P[0]‰。
	BeforeEffect    bool // 施加前是否派发 EventBeforeEffect 允许替换比例与时长。
}

// Apply 计算护盾值并为目标施加护盾。
func (g Grant) Apply(c skill.Context) {
	if g.FromEventAmount {
		amount := min(skill.ScalePermille(c.GetAmount(), c.Params()[0]), skill.ScalePermille(c.TargetUnit().MaxHP(), c.Params()[1]))
		c.Shield(c.TargetUnit(), amount, c.Params()[2])
		return
	}
	if g.BeforeEffect {
		c.SetAmount(c.Params()[0])
		c.SetDuration(c.Params()[1])
		enhanced := c.Emit(skill.EventBeforeEffect)
		c.Shield(c.TargetUnit(), skill.ScalePermille(c.OwnerUnit().MaxHP(), c.GetAmount()), c.GetDuration())
		if enhanced != 0 {
			c.NoticeAs(c.TargetUnit(), enhanced)
		}
		return
	}
	c.Shield(c.TargetUnit(), skill.ScalePermille(c.OwnerUnit().MaxHP(), c.Params()[0]), c.Params()[1])
}

// Reflect 按护盾已吸收伤害的 P[0]‰（受施盾者攻击力 P[1]‰ 限制）反击最后攻击者。
type Reflect struct{}

// Apply 结算护盾反伤。
func (Reflect) Apply(c skill.Context) {
	damage := min(skill.ScalePermille(c.GetAmount(), c.Params()[0]), skill.ScalePermille(c.AttackPower(), c.Params()[1]))
	c.Hurt(c.ActorUnit(), damage)
}

// CleanseOrShield 优先为一名队友解控，无队友需要解控时为自身加盾。
type CleanseOrShield struct{}

// Apply 尝试净化队友，未净化时为持有者施加护盾。
func (CleanseOrShield) Apply(c skill.Context) {
	for _, ally := range c.Allies(c.OwnerUnit()) {
		if c.Clean(ally) {
			return
		}
	}
	c.Shield(c.OwnerUnit(), skill.ScalePermille(c.OwnerUnit().MaxHP(), c.Params()[0]), c.Params()[1])
}
