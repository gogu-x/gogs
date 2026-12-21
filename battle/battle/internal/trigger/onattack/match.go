// Package onattack 实现有效攻击事件触发行为。
package onattack

import "github.com/gogu-x/gogs/battle/battle/internal/skill"

// Trigger 判断有效攻击事件与持有者的关系。
type Trigger struct{}

// Match 判断本次行动能否触发攻击类被动，一次群攻只判断一次。
func (Trigger) Match(ctx skill.EventContext, owner skill.EventUnit, relation skill.EventRelation) bool {
	return ctx.Kind == skill.EventKindAttack && ctx.Hits > 0 && relation.Matches(owner, ctx.Source)
}
