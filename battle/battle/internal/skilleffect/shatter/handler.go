package shatter

import "github.com/gogu-x/gogs/battle/battle/internal/engine"

// Handler 处理碎冰效果。
type Handler struct{}

// Modify 为满足减速或控制条件的目标增加本次冰爆系数。
func (Handler) Modify(cfg engine.PassiveConfig) int64 {
	return cfg.BonusDamagePermille
}
