package ninethunder

import (
	"github.com/gogu-x/gogs/battle/battle/internal/engine"
)

// Handler 处理九霄劫效果。
type Handler struct{}

// Modify 按配置的触发次数周期提高本次天雷系数。
func (Handler) Modify(cfg engine.PassiveConfig) int64 {
	return cfg.BonusDamagePermille
}
