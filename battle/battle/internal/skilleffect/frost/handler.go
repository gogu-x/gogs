package frost

import (
	"github.com/gogu-x/gogs/battle/battle/internal/engine"
)

// Handler 处理凝霜效果。
type Handler struct{}

// Trigger 冰爆结算后为目标施加减速。
func (Handler) Trigger(cfg engine.PassiveConfig, ctx engine.PassiveContext) {
	ctx.ApplyStatus(cfg)
}
