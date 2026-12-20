package engine

import (
	"github.com/gogu-x/gogs/battle/battle/internal/trigger/charge"
	"github.com/gogu-x/gogs/battle/battle/internal/trigger/debuff"
	"github.com/gogu-x/gogs/battle/battle/internal/trigger/event"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
)

// PassiveHandler 在核心伤害前修饰倍率，或在事件满足条件后执行效果。
type PassiveHandler struct {
	Modify  func(PassiveConfig) int64
	Trigger func(PassiveConfig, PassiveContext)
}

// PassiveContext 提供本次事件与被动持有者可用的操作。
type PassiveContext struct {
	battle *Battle
	actor  *unit
	skill  SkillConfig
	report *passiveReport // 本次响应产生的直接效果。
	core   *passiveReport // 核心联动中的充能提示附到来源核心的末条战报。
	Event  event.Context
}

// modifiedTriggerEffect 逐目标判断前置强化条件，不改动原始配置或重复累计核心次数。
func (b *Battle) modifiedTriggerEffect(actor, target *unit, effect EffectConfig, ctx event.Context) (EffectConfig, []int32) {
	if ctx.PassiveID <= 0 {
		return effect, nil
	}
	ctx.Target = target.eventUnit()
	for _, status := range target.Statuses {
		if debuff.Match(status.Config.Kind, status.Config.Modifier.SpeedFlat) {
			ctx.TargetDebuffed = true
			break
		}
	}
	var modifiers []int32
	for _, cfg := range actor.Config.PassiveSynergies {
		if cfg.Handler.Modify != nil && actor.triggers.Match(cfg.ID, cfg.Condition, ctx, ctx.Source, b.elapsedMS, b.rng) {
			bonus := cfg.Handler.Modify(cfg)
			effect.CoefficientPermille += bonus
			if bonus != 0 {
				modifiers = append(modifiers, cfg.ID)
			}
		}
	}
	return effect, modifiers
}

// AddCharge 为已携带的核心被动补充积攒值，补满时仍按正常结算顺序触发。
func (ctx PassiveContext) AddCharge(id int32, gain int64, extraChance int32) {
	for _, core := range ctx.actor.Config.PassiveCharges {
		if core.PassiveID == id && gain > 0 {
			current := ctx.actor.getCharge(core.Kind)
			next := charge.Add(current, core.Condition.Threshold, gain, 1)
			if next < core.Condition.Threshold {
				next += ctx.battle.extraCount(extraChance)
			}
			ctx.actor.setCharge(core.Kind, next)
			if next > current {
				ctx.core.announce(ctx.report.id)
			}
			return
		}
	}
}

// ApplyDamage 用被动自身的处理器结算追加伤害，战报沿用配置的效果类型。
func (ctx PassiveContext) ApplyDamage(cfg PassiveConfig, handler EffectResolver) {
	if cfg.DamageCoefficientPermille <= 0 {
		return
	}
	kind := cfg.EffectType
	if kind == pb.EffectType_EFFECT_TYPE_UNSPECIFIED {
		kind = pb.EffectType_EFFECT_TYPE_DAMAGE
	}
	ctx.ApplyWith(cfg.TargetRule, EffectConfig{
		Kind: kind, CoefficientPermille: cfg.DamageCoefficientPermille,
	}, handler)
}

// ApplyStatus 按状态目标规则派发已编译的状态效果。
func (ctx PassiveContext) ApplyStatus(cfg PassiveConfig) {
	if cfg.Status != nil {
		ctx.Apply(cfg.StatusTargetRule, EffectConfig{Kind: pb.EffectType_EFFECT_TYPE_APPLY_STATUS, StatusID: cfg.Status.ID, Status: cfg.Status})
	}
}

// Apply 通过已注册的效果处理器执行治疗、状态等追加效果。
func (ctx PassiveContext) Apply(rule pb.TargetRule, effect EffectConfig) {
	ctx.ApplyWith(rule, effect, ctx.battle.strategies.Effects)
}

// ApplyWith 逐目标调用同一处理器计算并应用追加效果，不再累计命中次数。
func (ctx PassiveContext) ApplyWith(rule pb.TargetRule, effect EffectConfig, handler EffectResolver) {
	b := ctx.battle
	for _, target := range b.targets(ctx.actor, rule) {
		result, err := handler.Resolve(EffectContext{
			Actor: b.unitView(ctx.actor), Target: b.unitView(target), Skill: ctx.skill,
			Effect: effect, Rules: b.setup.Rules, RNG: b.rng,
		})
		if err != nil {
			b.emit(pb.BattleEventType_BATTLE_EVENT_TYPE_ACTION_CANCELLED,
				ctx.actor.Config.InstanceID, target.Config.InstanceID, ctx.skill.ID, "",
				0, target.HP, target.HP, eventInfo{Reason: pb.BattleEventReason_BATTLE_EVENT_REASON_EFFECT_ERROR}, nil)
			continue
		}
		b.applyResolution(ctx.actor, target, ctx.skill, result, handler, effectSource{passive: ctx.report})
	}
}
