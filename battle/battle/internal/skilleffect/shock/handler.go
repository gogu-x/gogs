package shock

import (
	"github.com/gogu-x/gogs/battle/battle/internal/engine"
)

// Handler 处理感电效果。
type Handler struct{}

// Trigger 天雷结算后为目标施加减防状态。
func (Handler) Trigger(cfg engine.PassiveConfig, ctx engine.PassiveContext) {
	ctx.ApplyStatus(cfg)
}
