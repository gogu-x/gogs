package thundersilence

import (
	"github.com/gogu-x/gogs/battle/battle/internal/engine"
)

// Handler 处理雷殛效果。
type Handler struct{}

// Trigger 天雷结算后对选中的目标施加沉默。
func (Handler) Trigger(cfg engine.PassiveConfig, ctx engine.PassiveContext) {
	ctx.ApplyStatus(cfg)
}
