package frostlink

import (
	"github.com/gogu-x/gogs/battle/battle/internal/engine"
)

// Handler 处理霜雷引效果。
type Handler struct{}

// Trigger 给本次触发之外的关联核心补充积攒值。
func (Handler) Trigger(cfg engine.PassiveConfig, ctx engine.PassiveContext) {
	for _, id := range cfg.Condition.SourcePassiveIDs {
		if id != ctx.Event.PassiveID {
			ctx.AddCharge(id, cfg.BonusChargeGain, cfg.ExtraChancePermille)
		}
	}
}
