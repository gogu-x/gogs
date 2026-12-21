// Package ondamaged 实现实际扣血受伤事件触发行为。
package ondamaged

import "github.com/gogu-x/gogs/battle/battle/internal/skill"

// Trigger 判断受伤事件与持有者的关系。
type Trigger struct{}

// Match 受伤按实际扣血的目标判断，包含持续伤害。
func (Trigger) Match(ctx skill.EventContext, owner skill.EventUnit, relation skill.EventRelation) bool {
	return ctx.Kind == skill.EventKindDamaged && ctx.Amount > 0 && relation.Matches(owner, ctx.Target)
}
