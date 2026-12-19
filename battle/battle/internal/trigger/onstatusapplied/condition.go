package onstatusapplied

import "github.com/gogu-x/gogs/battle/battle/internal/trigger/event"

// Match 施加或刷新状态按状态接受者判断，不包含到期和周期跳动。
func Match(ctx event.Context, owner event.Unit, relation event.Relation) bool {
	// 只有获得或刷新状态时才判断，状态到期和周期结算都跳过。
	if ctx.Kind != event.StatusApplied {
		return false
	}

	// 检查获得状态的单位与被动持有者的关系。
	if !relation.Matches(owner, ctx.Target) {
		return false
	}
	return true
}
