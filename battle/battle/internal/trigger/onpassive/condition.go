package onpassive

import "github.com/gogu-x/gogs/battle/battle/internal/trigger/event"

// Match 核心被动按持有者和来源编号判断。
func Match(ctx event.Context, owner event.Unit, relation event.Relation) bool {
	// 只处理核心被动事件，普通攻击和受伤事件由其他条件处理。
	if ctx.Kind != event.Passive {
		return false
	}

	// 需要有效的核心被动编号，技能自身附带的积攒效果没有该编号。
	if ctx.PassiveID <= 0 {
		return false
	}

	// 检查触发核心被动的单位与当前被动持有者的关系。
	if !relation.Matches(owner, ctx.Source) {
		return false
	}
	return true
}
