// Package onheal 实现实际回血事件触发行为。
package onheal

import "github.com/gogu-x/gogs/battle/battle/internal/skill"

// Trigger 判断治疗事件与持有者的关系。
type Trigger struct{}

// Match 回血按实际恢复生命的目标判断，排除满血和溢出的部分。
func (Trigger) Match(ctx skill.EventContext, owner skill.EventUnit, relation skill.EventRelation) bool {
	return ctx.Kind == skill.EventKindHeal && ctx.Amount > 0 && relation.Matches(owner, ctx.Target)
}
