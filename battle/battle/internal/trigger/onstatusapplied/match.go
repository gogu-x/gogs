// Package onstatusapplied 实现状态施加或刷新事件触发行为。
package onstatusapplied

import "github.com/gogu-x/gogs/battle/battle/internal/skill"

// Trigger 判断状态施加事件与持有者的关系。
type Trigger struct{}

// Match 施加或刷新状态按状态接受者判断，不包含到期和周期跳动。
func (Trigger) Match(ctx skill.EventContext, owner skill.EventUnit, relation skill.EventRelation) bool {
	return ctx.Kind == skill.EventKindStatusApplied && relation.Matches(owner, ctx.Target)
}
