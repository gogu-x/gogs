// Package onpassive 实现核心被动事件触发行为。
package onpassive

import "github.com/gogu-x/gogs/battle/battle/internal/skill"

// Trigger 判断核心被动事件与持有者的关系。
type Trigger struct{}

// Match 核心被动按持有者和来源编号判断。
func (Trigger) Match(ctx skill.EventContext, owner skill.EventUnit, relation skill.EventRelation) bool {
	return ctx.Kind == skill.EventKindPassive && ctx.PassiveID > 0 && relation.Matches(owner, ctx.Source)
}
