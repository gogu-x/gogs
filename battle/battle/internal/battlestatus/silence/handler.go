package silence

import "github.com/gogu-x/gogs/battle/battle/internal/engine"

// Handler 处理沉默状态。
type Handler struct{}

// Restrict 禁止施放主动技能，保留普攻和架势。
func (Handler) Restrict(result *engine.ActionRestrictions) {
	result.BlockActiveSkill = true
}
