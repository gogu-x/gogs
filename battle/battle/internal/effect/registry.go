// Package effect 汇总各类通用效果行为包，统一对外提供直出定义、通用 Action、核心联动与阶段效果注册表。
package effect

import (
	"github.com/gogu-x/gogs/battle/battle/internal/effect/attribute"
	"github.com/gogu-x/gogs/battle/battle/internal/effect/cooldown"
	"github.com/gogu-x/gogs/battle/battle/internal/effect/core"
	"github.com/gogu-x/gogs/battle/battle/internal/effect/extraattack"
	"github.com/gogu-x/gogs/battle/battle/internal/effect/heal"
	"github.com/gogu-x/gogs/battle/battle/internal/effect/modifier"
	"github.com/gogu-x/gogs/battle/battle/internal/effect/shield"
	"github.com/gogu-x/gogs/battle/battle/internal/effect/status"
	"github.com/gogu-x/gogs/battle/battle/internal/effect/timedbonus"
	"github.com/gogu-x/gogs/battle/battle/internal/effect/window"
	"github.com/gogu-x/gogs/battle/battle/internal/skill"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
)

// DefaultDefinitions 返回内置直出效果的配置定义。
func DefaultDefinitions() skill.EffectDefinitions {
	return skill.EffectDefinitions{
		skill.EffectDamage: {Kind: pb.EffectType_EFFECT_TYPE_DAMAGE},
		skill.EffectHeal:   {Kind: pb.EffectType_EFFECT_TYPE_HEAL},
		skill.EffectStatus: {Kind: pb.EffectType_EFFECT_TYPE_APPLY_STATUS, RequiresStatus: true},
	}
}

var registeredActions = map[skill.EffectType]skill.Action{
	skill.EffectAttackChange:     attribute.Attack{},
	skill.EffectDefenseChange:    attribute.Defense{},
	skill.EffectSpeedChange:      attribute.Speed{},
	skill.EffectExtraAttack:      extraattack.Action{},
	skill.EffectHealingBonus:     timedbonus.HealingBonus,
	skill.EffectBasicDamageBonus: timedbonus.BasicDamageBonus,
	skill.EffectDamageReduction:  timedbonus.DamageReduction,
	skill.EffectControlImmunity:  timedbonus.ControlImmunity{},
}

// LookupAction 返回配置指定的通用效果，未注册时返回 nil。
func LookupAction(kind skill.EffectType) skill.Action { return registeredActions[kind] }

// LookupCore 返回核心效果处理器及其时机。
func LookupCore(kind skill.EffectType) (skill.CoreHandler, bool) { return core.Lookup(kind) }

// EventEffect 为通用事件的普通效果生成处理器，治疗可额外以事件实际值或生命上限为基数。
func EventEffect(useEventAmount, useMaxHP bool) skill.Handler {
	return func(c skill.Context) {
		if c.StepHasStatus() {
			c.ApplyStepStatus()
			return
		}
		c.ApplyStepDirect(useEventAmount, useMaxHP)
	}
}

// phaseEffects 将所有阶段效果枚举绑定到统一的通用效果行为结构体（实现 skill.Effect）。
var phaseEffects = map[skill.EffectType]skill.Effect{
	// 前置参数修正（modifier）
	skill.EffectRend:     modifier.ReplaceAmountAndDuration{},
	skill.EffectRampart:  modifier.ReplaceAmountAndDuration{},
	skill.EffectPierce:   modifier.ReplaceAmount{},
	skill.EffectLotus:    modifier.ReplaceAmount{},
	skill.EffectCurse:    modifier.ReplaceDuration{},
	skill.EffectRotation: modifier.ReplaceDuration{},
	skill.EffectCrescent: modifier.ScaleAmount{},
	skill.EffectRestore:  modifier.AddTargetMaxHP{},

	// 治疗与持续治疗（heal）
	skill.EffectSpring:        heal.Direct{Target: heal.TargetLowestAlly, Basis: heal.BasisAttack, DirectEvent: true, BeforeEffect: true, BeforeIsCoefficient: true, AfterEffect: true},
	skill.EffectSplit:         heal.Direct{Target: heal.TargetOtherLowestAlly, Basis: heal.BasisEventAmount, ApplyOnHealed: true},
	skill.EffectRescue:        heal.Direct{Target: heal.TargetCurrent, Basis: heal.BasisAttack, DirectEvent: true, BeforeEffect: true, AfterEffect: true},
	skill.EffectNectar:        heal.Direct{Target: heal.TargetLowestAlly, Basis: heal.BasisAttack, DirectEvent: true, AfterEffect: true, AfterUsesAttack: true, EmitOverflow: true},
	skill.EffectMelt:          heal.Direct{Target: heal.TargetLowestAlly, Basis: heal.BasisAttack, DirectEvent: true, ApplyOnHealed: true},
	skill.EffectWatch:         heal.Direct{Target: heal.TargetLowestAlly, Basis: heal.BasisOwnerMaxHP, DirectEvent: true, AfterEffect: true, AfterUsesActual: true},
	skill.EffectMutual:        heal.Direct{Target: heal.TargetActor, Basis: heal.BasisEventAmount, SameTargetRatioIdx: 1},
	skill.EffectBloodBlade:    heal.Direct{Target: heal.TargetOwner, Basis: heal.BasisEventAmount, DirectEvent: true, CapByOwnerMaxHPIdx: 1},
	skill.EffectSpringThunder: heal.Group{ApplyOnHealed: true},
	skill.EffectHarmony:       heal.Group{PairedTargets: true, EmitAfterEach: true},
	skill.EffectPetals:        heal.HOT{OwnerOnly: false},
	skill.EffectRegulate:      heal.HOT{OwnerOnly: true},

	// 护盾（shield）
	skill.EffectHeartGuard:    shield.Grant{BeforeEffect: true},
	skill.EffectBrotherhood:   shield.Grant{},
	skill.EffectOverflow:      shield.Grant{FromEventAmount: true},
	skill.EffectReflectShield: shield.Reflect{},
	skill.EffectFeather:       shield.CleanseOrShield{},

	// 属性增减（attribute）
	skill.EffectBreakLine: attribute.DebuffDefense{},
	skill.EffectClearPath: attribute.SpreadDefenseDebuff{},
	skill.EffectPulse:     attribute.BuffOwner{WithAttack: true},
	skill.EffectEvade:     attribute.BuffOwner{RemoveControl: true},
	skill.EffectPack:      attribute.BuffTargetSpeed{},

	// 追加攻击（extraattack）
	skill.EffectPartnerShot: extraattack.Single{},
	skill.EffectScatter:     extraattack.Splash{},
	skill.EffectMoon:        extraattack.Bounce{},

	// 限时附伤与强化（timedbonus）
	skill.EffectChargeStrike: timedbonus.ReserveHit{TargetOwner: true, Kind: skill.NextBasicAttack, Priority: 2, UseDurationCtx: true, ValueIdx: 0, DispelWithSrc: true},
	skill.EffectReturnDragon: timedbonus.ReserveHit{TargetOwner: true, Kind: skill.NextBasicFlat, Priority: 4, DurationIdx: 1, ValueIdx: 0, ScaleEvent: true},
	skill.EffectGift:         timedbonus.ReserveHit{Kind: skill.NextBasicFlat, Priority: 1, DurationIdx: 1, ValueIdx: 0, ScaleEvent: true, CapAttackIdx: 2, KeepMax: true},
	skill.EffectReplyShield:  timedbonus.ReserveHit{Kind: skill.NextBasicAttack, Priority: 3, DurationIdx: 0, ValueIdx: 1},
	skill.EffectBattleSong:   timedbonus.ReserveHit{Kind: skill.NextSkillAttack, Priority: 1, DurationIdx: 1, ValueIdx: 0},
	skill.EffectDoubleEdge:   timedbonus.ForceCrit{},
	skill.EffectDrawThunder:  timedbonus.AddCoreCharge{CoreKind: pb.EffectType_EFFECT_TYPE_THUNDER},

	// 状态、净化与暂缓（status）
	skill.EffectCleanse:    status.Cleanse{},
	skill.EffectIgnite:     status.Burn{},
	skill.EffectPoison:     status.StackPoison{},
	skill.EffectVenomBurst: status.BurstPoison{},
	skill.EffectDetonate:   status.DetonateBurn{},
	skill.EffectSpread:     status.SpreadAura{},
	skill.EffectSeal:       status.DispelOrSilence{},
	skill.EffectMarrow:     status.ReduceHealing{},
	skill.EffectDeferWound: status.DeferWound{},
	skill.EffectAvert:      status.CancelWound{},
	skill.EffectChime:      status.ChimeWound{},

	// 冷却缩减（cooldown）
	skill.EffectInsight: cooldown.ShortenLongest{},
	skill.EffectShift:   cooldown.ShareCooldown{},

	// 配合窗口与印记（window）
	skill.EffectOpenWindow: window.Open{},
	skill.EffectAbyss:      window.Mark{},
	skill.EffectRupture:    window.UpgradeMarkCap{},
	skill.EffectDevour:     window.TransferMark{},
}

// LookupPhase 按效果类型返回同步阶段处理器。
func LookupPhase(kind skill.EffectType) skill.Handler {
	eff := phaseEffects[kind]
	if eff == nil {
		return nil
	}
	return eff.Apply
}
