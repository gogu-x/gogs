// Package modifier 提供统一的前置参数修正效果行为（替换数值、替换时长、缩放系数、叠加最大生命）。
package modifier

import "github.com/gogu-x/gogs/battle/battle/internal/skill"

// ReplaceAmount 将当前结算数值替换为 P[0]。
type ReplaceAmount struct{}

// Apply 替换本次结算的 Amount。
func (ReplaceAmount) Apply(c skill.Context) {
	c.SetAmount(c.Params()[0])
}

// ReplaceDuration 将当前持续时长替换为 P[0]。
type ReplaceDuration struct{}

// Apply 替换本次结算的 Duration。
func (ReplaceDuration) Apply(c skill.Context) {
	c.SetDuration(c.Params()[0])
}

// ReplaceAmountAndDuration 同时将当前结算数值与持续时长替换为 P[0] 和 P[1]。
type ReplaceAmountAndDuration struct{}

// Apply 同时替换本次结算的 Amount 和 Duration。
func (ReplaceAmountAndDuration) Apply(c skill.Context) {
	c.SetAmount(c.Params()[0])
	c.SetDuration(c.Params()[1])
}

// ScaleAmount 按千分比 P[0] 放大当前结算数值。
type ScaleAmount struct{}

// Apply 按千分比缩放本次结算的 Amount。
func (ScaleAmount) Apply(c skill.Context) {
	c.SetAmount(skill.ScalePermille(c.GetAmount(), c.Params()[0]))
}

// AddTargetMaxHP 将目标最大生命的 P[0]‰ 叠加到当前结算数值。
type AddTargetMaxHP struct{}

// Apply 按目标最大生命千分比增加本次结算的 Amount。
func (AddTargetMaxHP) Apply(c skill.Context) {
	c.SetAmount(c.GetAmount() + skill.ScalePermille(c.TargetUnit().MaxHP(), c.Params()[0]))
}
