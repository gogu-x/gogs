package stun

import "github.com/gogu-x/gogs/battle/battle/internal/engine"

// Handler 处理眩晕状态。
type Handler struct{}

// Restrict 让已接受的动作跳过出手，同时禁止开启架势。
func (Handler) Restrict(result *engine.ActionRestrictions) {
	result.SkipAction = true
	result.BlockGuard = true
}
