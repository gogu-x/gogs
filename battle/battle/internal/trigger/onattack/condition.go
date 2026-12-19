package onattack

import "github.com/gogu-x/gogs/battle/battle/internal/trigger/event"

// Match 判断本次行动能否触发攻击类被动，一次群攻只判断一次。
func Match(ctx event.Context, owner event.Unit, relation event.Relation) bool {
	// 只处理原技能结算完所有目标后发出的攻击事件。
	if ctx.Kind != event.Attack {
		return false
	}

	// 普攻或主动技能必须至少让一个目标实际扣血，同一目标只算一次命中。
	if ctx.Hits <= 0 {
		return false
	}

	// 用攻击者判断是否符合被动要求的关系（自己、其他友方或敌方）。
	if !relation.Matches(owner, ctx.Source) {
		return false
	}
	return true
}
