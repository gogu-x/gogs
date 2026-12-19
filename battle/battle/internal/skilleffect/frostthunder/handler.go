package frostthunder

import (
	"github.com/gogu-x/gogs/battle/battle/internal/engine"
)

// Handler 处理劫霜鸣效果。
type Handler struct{}

// Trigger 共鸣条件满足后先造成伤害再施加眩晕。
func Trigger(cfg engine.PassiveConfig, ctx engine.PassiveContext) {
	ctx.ApplyDamage(cfg, Handler{})
	ctx.ApplyStatus(cfg)
}

// Resolve 计算劫霜鸣的伤害和暴击结果。
func (Handler) Resolve(context engine.EffectContext) (engine.EffectResolution, error) {
	base := max(int64(1), context.Actor.Attack-context.Target.Defense)
	amount := base*context.Effect.CoefficientPermille/1000 + context.Effect.Flat
	amount, critical := context.RollDamage(amount)
	return engine.EffectResolution{
		Kind: context.Effect.Kind, Amount: amount, Critical: critical,
	}, nil
}

// Apply 扣除劫霜鸣造成的生命值并记录战报。
func (Handler) Apply(context engine.EffectApplyContext, result engine.EffectResolution) error {
	return engine.ApplyDamage(context, result)
}
