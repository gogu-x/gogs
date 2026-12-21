package internal

import (
	"github.com/gogu-x/gogs/battle/battle/internal/buff"
	"github.com/gogu-x/gogs/battle/battle/internal/condition"
	"github.com/gogu-x/gogs/battle/battle/internal/effect"
	"github.com/gogu-x/gogs/battle/battle/internal/engine"
	"github.com/gogu-x/gogs/battle/battle/internal/skill"
	"github.com/gogu-x/gogs/battle/battle/internal/targeting"
	"github.com/gogu-x/gogs/battle/battle/internal/trigger"
)

// init 在最外层装配点将上层目标选择、条件检测、事件触发与技能效果行为注册表注入底层 engine。
func init() {
	engine.RegisterBehaviors(skill.Behaviors{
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
