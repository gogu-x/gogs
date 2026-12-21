package engine

import (
	"github.com/gogu-x/gogs/battle/battle/internal/buff"
	"github.com/gogu-x/gogs/battle/battle/internal/condition"
	"github.com/gogu-x/gogs/battle/battle/internal/effect"
	"github.com/gogu-x/gogs/battle/battle/internal/skill"
	"github.com/gogu-x/gogs/battle/battle/internal/targeting"
	"github.com/gogu-x/gogs/battle/battle/internal/trigger"
)

// init 为 engine 包独立单元测试注入默认上层行为注册表。
func init() {
	RegisterBehaviors(skill.Behaviors{
		Targets:           targeting.Default(),
		OrderHealing:      targeting.OrderHealing,
		CompileCondition:  condition.Compile,
		CompileCharge:     condition.CompileCharge,
		CompileEventRule:  trigger.CompileEventConditions,
		MatchAttack:       trigger.MatchAttack,
		MatchDeath:        trigger.MatchDeath,
		NewEventState:     trigger.NewState,
		EffectDefinitions: effect.DefaultDefinitions(),
		LookupAction:      effect.LookupAction,
		LookupBuff:        buff.Lookup,
		CompileBuff:       buff.Compile,
		EventEffect:       effect.EventEffect,
	})
}
