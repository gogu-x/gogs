// Package effect 汇总各类通用与机制效果动作包，统一对外提供直出定义（1~3）与全量 skill.Action 注册表（4~50）。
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

// DefaultDefinitions 返回内置直出效果（1~3）的配置定义。
func DefaultDefinitions() skill.EffectDefinitions {
	return skill.EffectDefinitions{
		skill.EffectDamage: {Kind: pb.EffectType_EFFECT_TYPE_DAMAGE},
		skill.EffectHeal:   {Kind: pb.EffectType_EFFECT_TYPE_HEAL},
		skill.EffectStatus: {Kind: pb.EffectType_EFFECT_TYPE_APPLY_STATUS, RequiresStatus: true},
	}
}

var registeredActions = map[skill.EffectType]skill.Action{
	// 核心联动动作（5~10）
	skill.EffectCoreApplyStatus:     core.ApplyStatus{},
	skill.EffectCoreBonusDamage:     core.AddBonusDamage{},
	skill.EffectCoreExtraDamage:     core.ExtraDamage{},
	skill.EffectCoreHealAndStatus:   core.HealAndStatus{},
	skill.EffectCoreChargeOther:     core.ChargeOtherCore{},
	skill.EffectCoreDamageAndStatus: core.DamageAndStatus{},

	// 属性增减与扩散（11~15）
	skill.EffectAttackChange:        attribute.Attack{},
	skill.EffectDefenseChange:       attribute.Defense{},
	skill.EffectSpeedChange:         attribute.Speed{},
	skill.EffectMultiAttr:           attribute.MultiAttr{},
	skill.EffectSpreadDefenseDebuff: attribute.SpreadDefenseDebuff{},

	// 限时加成、免控与保留附伤（16~20）
	skill.EffectHealingBonus:     timedbonus.HealingBonus,
	skill.EffectBasicDamageBonus: timedbonus.BasicDamageBonus,
	skill.EffectDamageReduction:  timedbonus.DamageReduction,
	skill.EffectControlImmunity:  timedbonus.ControlImmunity{},
	skill.EffectReserveHit:       timedbonus.ReserveHit{},

	// 追加攻击与核心充能（21~25）
	skill.EffectExtraAttack:    extraattack.Action{},
	skill.EffectSplashAttack:   extraattack.Splash{},
	skill.EffectBounceAttack:   extraattack.Bounce{},
	skill.EffectForceCritPhase: timedbonus.ForceCrit{},
	skill.EffectAddBuffCharge:  timedbonus.AddBuffCharge{},

	// 治疗与持续治疗（26~28）
	skill.EffectDirectHeal: heal.Direct{},
	skill.EffectGroupHeal:  heal.Group{},
	skill.EffectApplyHOT:   heal.HOT{},

	// 护盾与反伤（29~31）
	skill.EffectGrantShield:     shield.Grant{},
	skill.EffectReflectDamage:   shield.Reflect{},
	skill.EffectCleanseOrShield: shield.CleanseOrShield{},

	// 前置上下文参数修正（32~34）
	skill.EffectOverrideContext:    modifier.OverrideContext{},
	skill.EffectScaleContextAmount: modifier.ScaleAmount{},
	skill.EffectAddContextByHP:     modifier.AddTargetMaxHP{},

	// 状态、净化、驱散与 DOT（35~42）
	skill.EffectCleanse:         status.Cleanse{},
	skill.EffectApplyBurn:       status.Burn{},
	skill.EffectStackPoison:     status.StackPoison{},
	skill.EffectBurstPoison:     status.BurstPoison{},
	skill.EffectDetonateBurn:    status.DetonateBurn{},
	skill.EffectSpreadAura:      status.SpreadAura{},
	skill.EffectDispelOrSilence: status.DispelOrSilence{},
	skill.EffectModifyHealScale: status.ReduceHealing{},

	// 暂缓伤害（43~45）
	skill.EffectDeferWound:  status.DeferWound{},
	skill.EffectCancelWound: status.CancelWound{},
	skill.EffectChimeWound:  status.ChimeWound{},

	// 冷却缩减（46~47）
	skill.EffectShortenCooldown: cooldown.ShortenLongest{},
	skill.EffectShareCooldown:   cooldown.ShareCooldown{},

	// 配合窗口与归墟印记（48~51）
	skill.EffectOpenWindow:     window.Open{},
	skill.EffectMark:           window.Mark{},
	skill.EffectUpgradeMarkCap: window.UpgradeMarkCap{},
	skill.EffectTransferMark:   window.TransferMark{},
}

// LookupAction 返回配置指定的效果动作（5~51），未注册时返回 nil。
func LookupAction(kind skill.EffectType) skill.Action { return registeredActions[kind] }

// EventEffect 为通用事件的普通直出效果（1~3）生成处理器，治疗可额外以事件实际值或生命上限为基数。
func EventEffect(useEventAmount, useMaxHP bool) skill.Handler {
	return func(c skill.Context) {
		if c.StepHasStatus() {
			c.ApplyStepStatus()
			return
		}
		c.ApplyStepDirect(useEventAmount, useMaxHP)
	}
}
