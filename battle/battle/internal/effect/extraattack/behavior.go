package extraattack

import "github.com/gogu-x/gogs/battle/battle/internal/skill"

// Single 对当前目标结算一次可暴击的追击，支持前置系数修改与后置扩散联动。
type Single struct{}

// Apply 执行单体追击并派发前后联动。
func (Single) Apply(c skill.Context) {
	c.SetAmount(c.Params()[0])
	enhanced := c.Emit(skill.EventBeforeEffect)
	c.Attack(c.TargetUnit(), c.GetAmount(), true)
	if enhanced != 0 {
		c.NoticeAs(c.TargetUnit(), enhanced)
	}
	c.Emit(skill.EventAfterEffect)
}

// Splash 按站位选取除当前目标外的限定数量敌人结算追加攻击。
type Splash struct{}

// Apply 对其余敌方目标逐个结算追加攻击。
func (Splash) Apply(c skill.Context) {
	for i, enemy := range c.Enemies(c.TargetUnit(), false) {
		if int64(i) >= c.Params()[0] {
			break
		}
		c.Attack(enemy, c.Params()[1], true)
	}
}

// Bounce 从主目标起按参数段数连续弹射攻击，绑定前置强化时优先选低血敌人。
type Bounce struct{}

// Apply 逐段结算弹射攻击并恢复主目标。
func (Bounce) Apply(c skill.Context) {
	first := c.TargetUnit()
	targets := append([]skill.Unit{first}, c.Enemies(first, c.Linked(skill.EventBeforeEffect) != 0)...)
	for i, target := range targets {
		if i >= len(c.Params()) {
			break
		}
		c.SetTargetUnit(target)
		c.SetAmount(c.Params()[i])
		enhanced := c.Emit(skill.EventBeforeEffect)
		c.Attack(target, c.GetAmount(), true)
		if enhanced != 0 {
			c.NoticeAs(target, enhanced)
		}
	}
	c.SetTargetUnit(first)
	c.Emit(skill.EventAfterEffect)
}
