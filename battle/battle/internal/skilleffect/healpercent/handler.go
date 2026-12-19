// Package healpercent 处理以事件实际数值或自身生命上限为基数的百分比治疗。
package healpercent

import (
	"math/bits"

	"github.com/gogu-x/gogs/battle/battle/internal/engine"
	"github.com/gogu-x/gogs/battle/battle/internal/skilleffect/heal"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
)

// Handler 为本次治疗固定事件基数，施加给多个目标时分别检查缺失生命。
type Handler struct {
	EventAmount int64
	UseMaxHP    bool
}

// Resolve 按千分比向下取整，保留乘法高位并将治疗量限制在目标缺失生命值内。
func (h Handler) Resolve(ctx engine.EffectContext) (engine.EffectResolution, error) {
	base := h.EventAmount
	if h.UseMaxHP {
		base = ctx.Actor.MaxHP
	}
	hi, lo := bits.Mul64(uint64(base), uint64(ctx.Effect.CoefficientPermille))
	amount := uint64(ctx.Target.MaxHP - ctx.Target.HP)
	if hi < 1000 {
		value, _ := bits.Div64(hi, lo, 1000)
		amount = min(value, amount)
	}
	return engine.EffectResolution{Kind: pb.EffectType_EFFECT_TYPE_HEAL, Amount: int64(amount)}, nil
}

// Apply 沿用普通治疗的生命写入与战报规则。
func (Handler) Apply(ctx engine.EffectApplyContext, result engine.EffectResolution) error {
	return heal.Handler{}.Apply(ctx, result)
}
