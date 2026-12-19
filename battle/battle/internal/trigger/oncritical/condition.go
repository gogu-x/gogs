package oncritical

import "github.com/gogu-x/gogs/battle/battle/internal/trigger/event"

// Match 暴击按造成正数暴击伤害的来源判断。
func Match(ctx event.Context, owner event.Unit, relation event.Relation) bool {
	// 一次暴击也会发出受伤事件，这里只响应单独的暴击事件。
	if ctx.Kind != event.Critical {
		return false
	}

	// 确认这次伤害在结算时确实被标记为暴击。
	if !ctx.Critical {
		return false
	}

	// 暴击必须实际扣除目标的生命。
	if ctx.Amount <= 0 {
		return false
	}

	// 检查打出暴击的单位与被动持有者的关系。
	if !relation.Matches(owner, ctx.Source) {
		return false
	}
	return true
}
