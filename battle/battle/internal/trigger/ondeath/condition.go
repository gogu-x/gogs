package ondeath

import "github.com/gogu-x/gogs/battle/battle/internal/trigger/event"

// Match 死亡按生命首次由正数降至零的目标判断。
func Match(ctx event.Context, owner event.Unit, relation event.Relation) bool {
	// 只响应死亡事件，跳过同一次伤害产生的受伤和暴击事件。
	if ctx.Kind != event.Death {
		return false
	}

	// 致命一击必须有实际扣血量。
	if ctx.Amount <= 0 {
		return false
	}

	// 检查死亡单位与被动持有者的关系。
	if !relation.Matches(owner, ctx.Target) {
		return false
	}
	return true
}
