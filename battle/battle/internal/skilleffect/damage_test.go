package skilleffect

import (
	"testing"

	"github.com/gogu-x/gogs/battle/battle/internal/engine"
	"github.com/gogu-x/gogs/battle/battle/internal/skilleffect/damage"
	"github.com/gogu-x/gogs/battle/battle/internal/skilleffect/frostthunder"
	"github.com/gogu-x/gogs/battle/battle/internal/skilleffect/iceburst"
	"github.com/gogu-x/gogs/battle/battle/internal/skilleffect/icicle"
	"github.com/gogu-x/gogs/battle/battle/internal/skilleffect/thunder"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
)

// TestDamageResolve 验证五种伤害的战报类型、逐步取整、随机数顺序和伤害下限。
func TestDamageResolve(t *testing.T) {
	for _, tc := range []struct {
		name    string
		handler Handler
		kind    pb.EffectType
	}{
		{"普通伤害", damage.Handler{}, pb.EffectType_EFFECT_TYPE_DAMAGE},
		{"冰爆", iceburst.Handler{}, pb.EffectType_EFFECT_TYPE_ICE_BURST},
		{"天雷", thunder.Handler{}, pb.EffectType_EFFECT_TYPE_THUNDER},
		{"冰锥", icicle.Handler{}, pb.EffectType_EFFECT_TYPE_ICE_BURST},
		{"劫霜鸣", frostthunder.Handler{}, pb.EffectType_EFFECT_TYPE_DAMAGE},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := engine.EffectContext{
				Actor:  engine.UnitView{Attack: 103},
				Target: engine.UnitView{Defense: 28},
				Effect: engine.EffectConfig{Kind: tc.kind, CoefficientPermille: 1450, Flat: 8},
				Rules:  engine.Rules{DamageVariancePermille: 51, CritChancePermille: 300, CritMultiplierPermille: 1550},
				RNG:    engine.NewRNG(42),
			}
			check := func(amount int64, critical bool) {
				t.Helper()
				got, err := tc.handler.Resolve(ctx)
				if err != nil {
					t.Fatal(err)
				}
				want := engine.EffectResolution{Kind: tc.kind, Amount: amount, Critical: critical}
				if got != want {
					t.Fatalf("结算结果为 %+v，期望 %+v", got, want)
				}
			}
			// 种子 42 的首两次抽取为浮动 +30‰、暴击判定 291，伤害依次为 116、119、184。
			check(184, true)
			// 关闭浮动和暴击后不消耗随机数。攻防差保底发生在乘系数之前。
			ctx.Rules = engine.Rules{}
			ctx.Actor.Attack, ctx.Effect.CoefficientPermille = 1, 2300
			check(10, false)
			ctx.Effect.Flat, ctx.Effect.CoefficientPermille = 0, 500
			check(1, false)
			reference := engine.NewRNG(42)
			reference.Uint64()
			reference.Uint64()
			if ctx.RNG.Uint64() != reference.Uint64() {
				t.Fatal("浮动或暴击额外消耗了随机数")
			}
		})
	}
}
