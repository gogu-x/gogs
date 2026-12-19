package thunderhaste

import (
	"github.com/gogu-x/gogs/battle/battle/internal/engine"
)

// Handler 处理疾雷效果。
type Handler struct{}

// Trigger 天雷结算后为自身施加攻击和速度增益。
func (Handler) Trigger(cfg engine.PassiveConfig, ctx engine.PassiveContext) {
	ctx.ApplyStatus(cfg)
}
