package icearmor

import (
	"github.com/gogu-x/gogs/battle/battle/internal/engine"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
)

// Handler 处理玄冰甲效果。
type Handler struct{}

// Trigger 先结算治疗，再给自身施加防御状态。
func (Handler) Trigger(cfg engine.PassiveConfig, ctx engine.PassiveContext) {
	if cfg.HealCoefficientPermille > 0 {
		ctx.Apply(cfg.TargetRule, engine.EffectConfig{
			Kind:                pb.EffectType_EFFECT_TYPE_HEAL,
			CoefficientPermille: cfg.HealCoefficientPermille,
		})
	}
	ctx.ApplyStatus(cfg)
}
