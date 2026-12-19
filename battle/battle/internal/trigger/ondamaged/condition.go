package ondamaged

import "github.com/gogu-x/gogs/battle/battle/internal/trigger/event"

// Match 受伤按实际扣血的目标判断，包含持续伤害。
func Match(ctx event.Context, owner event.Unit, relation event.Relation) bool {
	// 只处理受伤事件，直接伤害和持续伤害都能产生此事件。
	if ctx.Kind != event.Damaged {
		return false
	}

	// 目标没有实际损失生命时，受伤被动不触发。
	if ctx.Amount <= 0 {
		return false
	}

	// 检查受伤者与被动持有者的关系，受伤者是伤害的目标。
	if !relation.Matches(owner, ctx.Target) {
		return false
	}
	return true
}
