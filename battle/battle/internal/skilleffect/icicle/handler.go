package icicle

import (
	"github.com/gogu-x/gogs/battle/battle/internal/engine"
)

// Handler 处理冰锥效果。
type Handler struct{}

// Trigger 在冰爆后按独立目标规则追加一次冰锥伤害。
func Trigger(cfg engine.PassiveConfig, ctx engine.PassiveContext) {
	ctx.ApplyDamage(cfg, Handler{})
}

// Resolve 计算冰锥的伤害和暴击结果。
func (Handler) Resolve(context engine.EffectContext) (engine.EffectResolution, error) {
	base := max(int64(1), context.Actor.Attack-context.Target.Defense)
	amount := base*context.Effect.CoefficientPermille/1000 + context.Effect.Flat
	amount, critical := context.RollDamage(amount)
	return engine.EffectResolution{
		Kind: context.Effect.Kind, Amount: amount, Critical: critical,
	}, nil
}

// Apply 扣除冰锥造成的生命值并记录战报。
func (Handler) Apply(context engine.EffectApplyContext, result engine.EffectResolution) error {
	return engine.ApplyDamage(context, result)
}
