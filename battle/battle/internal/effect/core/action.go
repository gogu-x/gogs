// Package core 实现核心伤害前置修饰与结算后通用联动动作（统一实现 skill.Action）。
package core

import (
	"fmt"

	"github.com/gogu-x/gogs/battle/battle/internal/skill"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
)

// ApplyStatus 按配置给目标施加核心联动状态。
type ApplyStatus struct{}

func (ApplyStatus) SelfTargeted() bool { return true }
func (ApplyStatus) NeedsStatus() bool  { return true }
func (ApplyStatus) MinSources() int    { return 1 }

// Check 校验核心施加状态的时机与无参约束。
func (ApplyStatus) Check(timing skill.EventType, _ pb.TargetRule, cfg *skill.ActionConfig) error {
	if timing != skill.EventAfterCore {
		return fmt.Errorf("核心施加状态仅支持 EventAfterCore 时机")
	}
	return cfg.Require()
}

// Apply 施加当前步骤绑定的状态。
func (ApplyStatus) Apply(c skill.Context, _ skill.Unit) { c.ApplyStepStatus() }

// AddBonusDamage 在核心伤害结算前累加额外伤害系数。
type AddBonusDamage struct{}

func (AddBonusDamage) SelfTargeted() bool { return true }
func (AddBonusDamage) NeedsStatus() bool  { return false }
func (AddBonusDamage) MinSources() int    { return 1 }

// Check 校验核心前置增伤的时机与系数。
func (AddBonusDamage) Check(timing skill.EventType, _ pb.TargetRule, cfg *skill.ActionConfig) error {
	if timing != skill.EventBeforeCoreDamage {
		return fmt.Errorf("核心前置增伤仅支持 EventBeforeCoreDamage 时机")
	}
	if err := cfg.Require(skill.ParamCoefficient); err != nil {
		return err
	}
	if cfg.Param(skill.ParamCoefficient) <= 0 {
		return fmt.Errorf("核心增伤系数须为正")
	}
	return nil
}

// Apply 累加核心伤害系数。
func (AddBonusDamage) Apply(c skill.Context, _ skill.Unit) {
	if bonus := c.ActionCfg().Param(skill.ParamCoefficient); bonus > 0 {
		c.SetAmount(c.GetAmount() + bonus)
	}
}

// ExtraDamage 按步骤配置的战报类型追加核心伤害。
type ExtraDamage struct{}

func (ExtraDamage) SelfTargeted() bool { return true }
func (ExtraDamage) NeedsStatus() bool  { return false }
func (ExtraDamage) MinSources() int    { return 1 }

// Check 校验核心追加伤害的时机与系数。
func (ExtraDamage) Check(timing skill.EventType, _ pb.TargetRule, cfg *skill.ActionConfig) error {
	if timing != skill.EventAfterCore {
		return fmt.Errorf("核心追加伤害仅支持 EventAfterCore 时机")
	}
	if err := cfg.Require(skill.ParamCoefficient); err != nil {
		return err
	}
	if cfg.Param(skill.ParamCoefficient) <= 0 {
		return fmt.Errorf("核心追加伤害系数须为正")
	}
	return nil
}

// Apply 结算追加核心伤害。
func (ExtraDamage) Apply(c skill.Context, _ skill.Unit) {
	c.ApplyStepDamage(c.ActionCfg().Param(skill.ParamCoefficient))
}

// HealAndStatus 治疗自身并施加核心联动状态。
type HealAndStatus struct{}

func (HealAndStatus) SelfTargeted() bool { return true }
func (HealAndStatus) NeedsStatus() bool  { return true }
func (HealAndStatus) MinSources() int    { return 1 }

// Check 校验核心治疗加状态的时机与系数。
func (HealAndStatus) Check(timing skill.EventType, _ pb.TargetRule, cfg *skill.ActionConfig) error {
	if timing != skill.EventAfterCore {
		return fmt.Errorf("核心自身治疗并施加状态仅支持 EventAfterCore 时机")
	}
	if err := cfg.Require(skill.ParamCoefficient); err != nil {
		return err
	}
	if cfg.Param(skill.ParamCoefficient) <= 0 {
		return fmt.Errorf("核心自身治疗系数须为正")
	}
	return nil
}

// Apply 执行自身治疗并施加状态。
func (HealAndStatus) Apply(c skill.Context, _ skill.Unit) {
	c.ApplyStepHealSelf(c.ActionCfg().Param(skill.ParamCoefficient))
	c.ApplyStepStatus()
}

// ChargeOtherCore 任一核心触发后为另一核心补充积攒。
type ChargeOtherCore struct{}

func (ChargeOtherCore) SelfTargeted() bool { return true }
func (ChargeOtherCore) NeedsStatus() bool  { return false }
func (ChargeOtherCore) MinSources() int    { return 2 }

// Check 校验核心联动充能的时机与参数。
func (ChargeOtherCore) Check(timing skill.EventType, _ pb.TargetRule, cfg *skill.ActionConfig) error {
	if timing != skill.EventAfterCore {
		return fmt.Errorf("关联充能仅支持 EventAfterCore 时机")
	}
	if err := cfg.Allow([]skill.ParamKey{skill.ParamGain}, []skill.ParamKey{skill.ParamExtraChance}); err != nil {
		return err
	}
	if cfg.Param(skill.ParamGain) <= 0 {
		return fmt.Errorf("核心充能量须为正")
	}
	if chance := cfg.Optional(skill.ParamExtraChance, 0); chance < 0 || chance > 1000 {
		return fmt.Errorf("额外充能概率须在 0 至 1000 之间")
	}
	return nil
}

// Apply 为来源列表中除当前核心外的其他核心补充积攒值。
func (ChargeOtherCore) Apply(c skill.Context, _ skill.Unit) {
	cfg := c.ActionCfg()
	gain := cfg.Param(skill.ParamGain)
	if gain <= 0 {
		return
	}
	extraChance := int32(cfg.Optional(skill.ParamExtraChance, 0))
	for _, id := range c.Sources() {
		if id != c.GetSourceID() {
			c.AddBuffCharge(id, gain, extraChance)
		}
	}
}

// DamageAndStatus 双核心共鸣后先结算范围伤害再施加控制状态。
type DamageAndStatus struct{}

func (DamageAndStatus) SelfTargeted() bool { return true }
func (DamageAndStatus) NeedsStatus() bool  { return true }
func (DamageAndStatus) MinSources() int    { return 1 }

// Check 校验核心共鸣伤害并施加状态的时机与系数。
func (DamageAndStatus) Check(timing skill.EventType, _ pb.TargetRule, cfg *skill.ActionConfig) error {
	if timing != skill.EventAfterCore {
		return fmt.Errorf("核心伤害并施加状态仅支持 EventAfterCore 时机")
	}
	if err := cfg.Require(skill.ParamCoefficient); err != nil {
		return err
	}
	if cfg.Param(skill.ParamCoefficient) <= 0 {
		return fmt.Errorf("核心共鸣伤害系数须为正")
	}
	return nil
}

// Apply 先结算伤害再施加状态。
func (DamageAndStatus) Apply(c skill.Context, _ skill.Unit) {
	c.ApplyStepDamage(c.ActionCfg().Param(skill.ParamCoefficient))
	c.ApplyStepStatus()
}
