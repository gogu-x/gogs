package skilleffect

import (
	"github.com/gogu-x/gogs/battle/battle/internal/engine"
	"github.com/gogu-x/gogs/battle/battle/internal/skilleffect/healpercent"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
)

// EventEffect 绑定事件被动的治疗基数，触发条件由 trigger 负责。
type EventEffect struct {
	UseEventAmount bool
	UseMaxHP       bool
}

// Trigger 先结算伤害或治疗，再按独立的目标规则施加状态。
func (effect EventEffect) Trigger(cfg engine.PassiveConfig, ctx engine.PassiveContext) {
	if cfg.DamageCoefficientPermille > 0 {
		ctx.Apply(cfg.TargetRule, engine.EffectConfig{
			Kind: pb.EffectType_EFFECT_TYPE_DAMAGE, CoefficientPermille: cfg.DamageCoefficientPermille,
		})
	}
	if cfg.HealCoefficientPermille > 0 {
		heal := engine.EffectConfig{Kind: pb.EffectType_EFFECT_TYPE_HEAL, CoefficientPermille: cfg.HealCoefficientPermille}
		if effect.UseEventAmount || effect.UseMaxHP {
			ctx.ApplyWith(cfg.TargetRule, heal, healpercent.Handler{EventAmount: ctx.Event.Amount, UseMaxHP: effect.UseMaxHP})
		} else {
			ctx.Apply(cfg.TargetRule, heal)
		}
	}
	ctx.ApplyStatus(cfg)
}
