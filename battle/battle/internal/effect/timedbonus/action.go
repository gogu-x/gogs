package timedbonus

import (
	"fmt"

	"github.com/gogu-x/gogs/battle/battle/internal/skill"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
)

type ratio struct{ kind skill.StatusBonus }

// Check 要求 value 和 duration_ms 均为正。
func (ratio) Check(_ skill.EventType, _ pb.TargetRule, cfg *skill.ActionConfig) error {
	if err := cfg.Require(skill.ParamValue, skill.ParamDurationMS); err != nil {
		return err
	}
	if cfg.Param(skill.ParamValue) <= 0 || cfg.Param(skill.ParamDurationMS) <= 0 {
		return fmt.Errorf("加成数值和持续时间须为正")
	}
	return nil
}

// Apply 为目标附加限时加成。
func (r ratio) Apply(c skill.Context, target skill.Unit) {
	cfg := c.ActionCfg()
	c.GrantBonus(target, cfg.Param(skill.ParamDurationMS), r.kind, cfg.Param(skill.ParamValue))
}

var (
	// HealingBonus 提高目标受到的治疗。
	HealingBonus skill.Action = ratio{skill.HealingBonus}
	// BasicDamageBonus 提高目标下一次有效普攻的伤害。
	BasicDamageBonus skill.Action = ratio{skill.BasicDamageBonus}
	// DamageReduction 降低目标受到的直接伤害。
	DamageReduction skill.Action = ratio{skill.DirectDamageReduction}
)

// ControlImmunity 使目标在持续时间内免疫新的眩晕和沉默。
type ControlImmunity struct{}

// Check 要求 duration_ms 为正。
func (ControlImmunity) Check(_ skill.EventType, _ pb.TargetRule, cfg *skill.ActionConfig) error {
	if err := cfg.Require(skill.ParamDurationMS); err != nil {
		return err
	}
	if cfg.Param(skill.ParamDurationMS) <= 0 {
		return fmt.Errorf("持续时间须为正")
	}
	return nil
}

// Apply 为目标附加控制免疫。
func (ControlImmunity) Apply(c skill.Context, target skill.Unit) {
	c.GrantBonus(target, c.ActionCfg().Param(skill.ParamDurationMS), skill.ControlImmunity, 0)
}

// ReserveHit 统一为目标保留下一次普攻或主动技能的附加伤害/追击。
// kind: 1 普攻追击(NextBasicAttack)，2 普攻固定附伤(NextBasicFlat)，3 主动技能追击(NextSkillAttack)。
type ReserveHit struct{}

// Check 校验保留附伤的参数。
func (ReserveHit) Check(_ skill.EventType, _ pb.TargetRule, cfg *skill.ActionConfig) error {
	if err := cfg.Allow(
		[]skill.ParamKey{skill.ParamKind, skill.ParamPriority, skill.ParamValue},
		[]skill.ParamKey{skill.ParamDurationMS, skill.ParamScaleEvent, skill.ParamAttackCap, skill.ParamKeepMax, skill.ParamDispelWithSrc},
	); err != nil {
		return err
	}
	if kind := cfg.Param(skill.ParamKind); kind < 1 || kind > 3 {
		return fmt.Errorf("附伤类型 kind 只能为 1、2 或 3")
	}
	if cfg.Param(skill.ParamPriority) <= 0 || cfg.Param(skill.ParamValue) <= 0 {
		return fmt.Errorf("优先级和附伤数值须为正")
	}
	if cfg.Has(skill.ParamDurationMS) && cfg.Param(skill.ParamDurationMS) <= 0 {
		return fmt.Errorf("持续时间须为正")
	}
	if cfg.Has(skill.ParamAttackCap) && cfg.Param(skill.ParamAttackCap) <= 0 {
		return fmt.Errorf("攻击上限系数须为正")
	}
	for _, flag := range []skill.ParamKey{skill.ParamScaleEvent, skill.ParamKeepMax, skill.ParamDispelWithSrc} {
		if v := cfg.Optional(flag, 0); v < 0 || v > 1 {
			return fmt.Errorf("标志参数 %s 只能为 0 或 1", flag)
		}
	}
	return nil
}

// Apply 计算附伤值与持续时间并写入目标的保留命中状态。
func (ReserveHit) Apply(c skill.Context, target skill.Unit) {
	cfg := c.ActionCfg()
	duration := c.GetDuration()
	if cfg.Has(skill.ParamDurationMS) {
		duration = cfg.Param(skill.ParamDurationMS)
	}
	value := cfg.Param(skill.ParamValue)
	if cfg.Optional(skill.ParamScaleEvent, 0) == 1 {
		value = skill.ScalePermille(c.GetAmount(), value)
	}
	if attackCap := cfg.Optional(skill.ParamAttackCap, 0); attackCap > 0 {
		value = min(value, skill.ScalePermille(c.AttackPower(), attackCap))
	}
	if cfg.Optional(skill.ParamKeepMax, 0) == 1 {
		value = max(value, c.StatusValue(target))
	}
	var dispelWith int32
	if cfg.Optional(skill.ParamDispelWithSrc, 0) == 1 {
		dispelWith = c.GetSourceID()
	}
	var bonusKind skill.StatusBonus
	switch cfg.Param(skill.ParamKind) {
	case 1:
		bonusKind = skill.NextBasicAttack
	case 2:
		bonusKind = skill.NextBasicFlat
	case 3:
		bonusKind = skill.NextSkillAttack
	}
	c.ReserveHit(target, duration, bonusKind, value, int(cfg.Param(skill.ParamPriority)), dispelWith)
}

// ForceCrit 按普攻前、确认命中、出手后三个阶段执行必暴与后置联动。
type ForceCrit struct{}

// SelfTargeted 声明该动作操作普攻结算上下文。
func (ForceCrit) SelfTargeted() bool { return true }

// Check 校验必暴三阶段钩子的时机与无参要求。
func (ForceCrit) Check(timing skill.EventType, _ pb.TargetRule, cfg *skill.ActionConfig) error {
	switch timing {
	case skill.EventBeforeBasicDamage, skill.EventBasicConfirmed, skill.EventBasicHit:
	default:
		return fmt.Errorf("强制暴击钩子仅支持普攻三阶段时机")
	}
	return cfg.Require()
}

// Apply 按当前阶段施加必暴、确认命中或派发后续联动。
func (ForceCrit) Apply(c skill.Context, _ skill.Unit) {
	switch c.CurrentStage() {
	case skill.PhaseBeforeHit:
		c.ForceCritical()
	case skill.PhaseConfirmed:
		c.ConfirmHit()
	case skill.PhaseAfterHit:
		c.Emit(skill.EventAfterEffect)
	}
}

// AddBuffCharge 为持有者指定编号的积攒型效果 Buff 补充层数。
type AddBuffCharge struct{}

// SelfTargeted 声明该动作作用于持有者身上的效果 Buff 进度。
func (AddBuffCharge) SelfTargeted() bool { return true }

// Check 校验目标 Buff 编号与充能量。
func (AddBuffCharge) Check(_ skill.EventType, _ pb.TargetRule, cfg *skill.ActionConfig) error {
	if err := cfg.Require(skill.ParamBuffID, skill.ParamGain); err != nil {
		return err
	}
	if cfg.Param(skill.ParamBuffID) <= 0 {
		return fmt.Errorf("目标效果 Buff 编号 buff_id 须为正")
	}
	if cfg.Param(skill.ParamGain) <= 0 {
		return fmt.Errorf("Buff 充能量 gain 须为正")
	}
	return nil
}

// Apply 补充指定效果 Buff 的积攒层数并推送提示。
func (AddBuffCharge) Apply(c skill.Context, _ skill.Unit) {
	cfg := c.ActionCfg()
	c.AddBuffCharge(int32(cfg.Param(skill.ParamBuffID)), cfg.Param(skill.ParamGain), 0)
	c.Notice(c.OwnerUnit())
}
