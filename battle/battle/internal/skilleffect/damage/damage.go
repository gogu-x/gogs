package damage

import (
	"github.com/gogu-x/gogs/battle/battle/internal/engine"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
)

// Handler 处理普通伤害效果。
type Handler struct{}

// Resolve 计算普通伤害的伤害和暴击结果。
func (Handler) Resolve(context engine.EffectContext) (engine.EffectResolution, error) {
	base := max(int64(1), context.Actor.Attack-context.Target.Defense)
	amount := base*context.Effect.CoefficientPermille/1000 + context.Effect.Flat
	amount, critical := context.RollDamage(amount)
	return engine.EffectResolution{
		Kind: pb.EffectType_EFFECT_TYPE_DAMAGE, Amount: amount, Critical: critical,
	}, nil
}

// Apply 扣除普通伤害造成的生命值并记录战报。
func (Handler) Apply(context engine.EffectApplyContext, result engine.EffectResolution) error {
	return engine.ApplyDamage(context, result)
}
