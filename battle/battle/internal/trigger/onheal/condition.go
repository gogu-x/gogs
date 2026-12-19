package onheal

import "github.com/gogu-x/gogs/battle/battle/internal/trigger/event"

// Match 回血按实际恢复生命的目标判断，排除满血和溢出的部分。
func Match(ctx event.Context, owner event.Unit, relation event.Relation) bool {
	// 只响应回血事件，装备提高生命上限不算治疗。
	if ctx.Kind != event.Heal {
		return false
	}

	// 只计算实际恢复的生命，满血时接受治疗不会触发。
	if ctx.Amount <= 0 {
		return false
	}

	// 按接受治疗的单位判断关系，例如“敌方回血”要看谁的生命值增加了。
	if !relation.Matches(owner, ctx.Target) {
		return false
	}
	return true
}
