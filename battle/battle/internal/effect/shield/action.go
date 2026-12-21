// Package shield 提供统一的护盾授予、护盾反伤与解控补盾动作。
package shield

import (
	"fmt"

	"github.com/gogu-x/gogs/battle/battle/internal/skill"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
)

// Grant 实现参数化的护盾施加动作。
type Grant struct{}

// Check 校验护盾参数。
func (Grant) Check(_ skill.EventType, _ pb.TargetRule, cfg *skill.ActionConfig) error {
	if err := cfg.Allow([]skill.ParamKey{skill.ParamRatio, skill.ParamDurationMS}, []skill.ParamKey{skill.ParamFromEvent, skill.ParamHPCap, skill.ParamEmitBefore}); err != nil {
		return err
	}
	if cfg.Param(skill.ParamRatio) <= 0 || cfg.Param(skill.ParamDurationMS) <= 0 {
		return fmt.Errorf("护盾比例与持续时间须为正")
	}
	for _, flag := range []skill.ParamKey{skill.ParamFromEvent, skill.ParamEmitBefore} {
		if v := cfg.Optional(flag, 0); v < 0 || v > 1 {
			return fmt.Errorf("标志参数 %s 只能为 0 或 1", flag)
		}
	}
	if cfg.Optional(skill.ParamFromEvent, 0) == 1 {
		if !cfg.Has(skill.ParamHPCap) || cfg.Param(skill.ParamHPCap) <= 0 {
			return fmt.Errorf("事件值转护盾必须配置正数 hp_cap")
		}
	} else if cfg.Has(skill.ParamHPCap) && cfg.Param(skill.ParamHPCap) <= 0 {
		return fmt.Errorf("护盾上限 hp_cap 须为正")
	}
	return nil
}

// Apply 计算护盾值并为目标施加护盾。
func (Grant) Apply(c skill.Context, target skill.Unit) {
	cfg := c.ActionCfg()
	ratio, dur := cfg.Param(skill.ParamRatio), cfg.Param(skill.ParamDurationMS)
	if cfg.Optional(skill.ParamFromEvent, 0) == 1 {
		amount := min(skill.ScalePermille(c.GetAmount(), ratio), skill.ScalePermille(target.MaxHP(), cfg.Param(skill.ParamHPCap)))
		c.Shield(target, amount, dur)
		return
	}
	if cfg.Optional(skill.ParamEmitBefore, 0) == 1 {
		c.SetAmount(ratio)
		c.SetDuration(dur)
		enhanced := c.Emit(skill.EventBeforeEffect)
		c.Shield(target, skill.ScalePermille(c.OwnerUnit().MaxHP(), c.GetAmount()), c.GetDuration())
		if enhanced != 0 {
			c.NoticeAs(target, enhanced)
		}
		return
	}
	c.Shield(target, skill.ScalePermille(c.OwnerUnit().MaxHP(), ratio), dur)
}

// Reflect 按护盾已吸收伤害的比例（受施盾者攻击力上限限制）反击最后攻击者。
type Reflect struct{}

// SelfTargeted 声明该动作作用于护盾最后攻击者 ActorUnit。
func (Reflect) SelfTargeted() bool { return true }

// Check 校验护盾反伤的时机与参数。
func (Reflect) Check(timing skill.EventType, _ pb.TargetRule, cfg *skill.ActionConfig) error {
	if timing != skill.EventShieldEnd {
		return fmt.Errorf("护盾反伤仅支持 EventShieldEnd 时机")
	}
	if err := cfg.Require(skill.ParamAbsorbRatio, skill.ParamAttackCap); err != nil {
		return err
	}
	if cfg.Param(skill.ParamAbsorbRatio) <= 0 || cfg.Param(skill.ParamAttackCap) <= 0 {
		return fmt.Errorf("反伤比例与攻击上限须为正")
	}
	return nil
}

// Apply 结算护盾反伤。
func (Reflect) Apply(c skill.Context, _ skill.Unit) {
	cfg := c.ActionCfg()
	damage := min(skill.ScalePermille(c.GetAmount(), cfg.Param(skill.ParamAbsorbRatio)), skill.ScalePermille(c.AttackPower(), cfg.Param(skill.ParamAttackCap)))
	c.Hurt(c.ActorUnit(), damage)
}

// CleanseOrShield 优先为一名队友解控，无队友需要解控时为自身加盾。
type CleanseOrShield struct{}

// SelfTargeted 声明该动作自行遍历队友或为自身加盾。
func (CleanseOrShield) SelfTargeted() bool { return true }

// Check 校验解控补盾的参数。
func (CleanseOrShield) Check(_ skill.EventType, _ pb.TargetRule, cfg *skill.ActionConfig) error {
	if err := cfg.Require(skill.ParamHPRatio, skill.ParamDurationMS); err != nil {
		return err
	}
	if cfg.Param(skill.ParamHPRatio) <= 0 || cfg.Param(skill.ParamDurationMS) <= 0 {
		return fmt.Errorf("护盾比例与持续时间须为正")
	}
	return nil
}

// Apply 尝试净化队友，未净化时为持有者施加护盾。
func (CleanseOrShield) Apply(c skill.Context, _ skill.Unit) {
	for _, ally := range c.Allies(c.OwnerUnit()) {
		if c.Clean(ally) {
			return
		}
	}
	cfg := c.ActionCfg()
	c.Shield(c.OwnerUnit(), skill.ScalePermille(c.OwnerUnit().MaxHP(), cfg.Param(skill.ParamHPRatio)), cfg.Param(skill.ParamDurationMS))
}
