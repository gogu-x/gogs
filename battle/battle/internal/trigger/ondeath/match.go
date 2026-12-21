// Package ondeath 实现单位阵亡事件触发行为。
package ondeath

import "github.com/gogu-x/gogs/battle/battle/internal/skill"

// Trigger 判断阵亡事件与持有者的关系。
type Trigger struct{}

// Match 死亡按生命首次由正数降至零的目标判断。
func (Trigger) Match(ctx skill.EventContext, owner skill.EventUnit, relation skill.EventRelation) bool {
	return ctx.Kind == skill.EventKindDeath && ctx.Amount > 0 && relation.Matches(owner, ctx.Target)
}
