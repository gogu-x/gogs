// Package oncritical 实现暴击伤害事件触发行为。
package oncritical

import "github.com/gogu-x/gogs/battle/battle/internal/skill"

// Trigger 判断暴击事件与持有者的关系。
type Trigger struct{}

// Match 暴击按造成正数暴击伤害的来源判断。
func (Trigger) Match(ctx skill.EventContext, owner skill.EventUnit, relation skill.EventRelation) bool {
	return ctx.Kind == skill.EventKindCritical && ctx.Critical && ctx.Amount > 0 && relation.Matches(owner, ctx.Source)
}
