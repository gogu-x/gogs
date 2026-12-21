// Package modifier 提供统一的前置上下文参数修正动作。
package modifier

import (
	"fmt"

	"github.com/gogu-x/gogs/battle/battle/internal/skill"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
)

// OverrideContext 替换前置阶段上下文中的 Amount 和/或 Duration。
type OverrideContext struct{}

// SelfTargeted 声明该动作修改当前结算上下文而非遍历单位。
func (OverrideContext) SelfTargeted() bool { return true }

// Check 校验前置修正时机以及至少配置 amount 或 duration_ms 其一。
func (OverrideContext) Check(timing skill.EventType, _ pb.TargetRule, cfg *skill.ActionConfig) error {
	if timing != skill.EventBeforeEffect {
		return fmt.Errorf("前置上下文修正仅支持 EventBeforeEffect 时机")
	}
	if err := cfg.Allow(nil, []skill.ParamKey{skill.ParamAmount, skill.ParamDurationMS}); err != nil {
		return err
	}
	if !cfg.Has(skill.ParamAmount) && !cfg.Has(skill.ParamDurationMS) {
		return fmt.Errorf("前置覆盖至少需配置 amount 或 duration_ms")
	}
	if cfg.Has(skill.ParamAmount) && cfg.Param(skill.ParamAmount) == 0 {
		return fmt.Errorf("覆盖数值 amount 不能为零")
	}
	if cfg.Has(skill.ParamDurationMS) && cfg.Param(skill.ParamDurationMS) <= 0 {
		return fmt.Errorf("覆盖时长 duration_ms 须为正")
	}
	return nil
}

// Apply 替换本次结算的 Amount 和/或 Duration。
func (OverrideContext) Apply(c skill.Context, _ skill.Unit) {
	cfg := c.ActionCfg()
	if cfg.Has(skill.ParamAmount) {
		c.SetAmount(cfg.Param(skill.ParamAmount))
	}
	if cfg.Has(skill.ParamDurationMS) {
		c.SetDuration(cfg.Param(skill.ParamDurationMS))
	}
}

// ScaleAmount 按千分比 multiplier 缩放当前结算数值。
type ScaleAmount struct{}

// SelfTargeted 声明该动作修改当前结算上下文。
func (ScaleAmount) SelfTargeted() bool { return true }

// Check 校验缩放倍率。
func (ScaleAmount) Check(timing skill.EventType, _ pb.TargetRule, cfg *skill.ActionConfig) error {
	if timing != skill.EventBeforeEffect {
		return fmt.Errorf("数值缩放仅支持 EventBeforeEffect 时机")
	}
	if err := cfg.Require(skill.ParamMultiplier); err != nil {
		return err
	}
	if cfg.Param(skill.ParamMultiplier) <= 0 {
		return fmt.Errorf("缩放千分比 multiplier 须为正")
	}
	return nil
}

// Apply 按千分比缩放本次结算的 Amount。
func (ScaleAmount) Apply(c skill.Context, _ skill.Unit) {
	c.SetAmount(skill.ScalePermille(c.GetAmount(), c.ActionCfg().Param(skill.ParamMultiplier)))
}

// AddTargetMaxHP 将目标最大生命的 hp_ratio‰ 叠加到当前结算数值。
type AddTargetMaxHP struct{}

// SelfTargeted 声明该动作修改当前结算上下文。
func (AddTargetMaxHP) SelfTargeted() bool { return true }

// Check 校验最大生命比例参数。
func (AddTargetMaxHP) Check(timing skill.EventType, _ pb.TargetRule, cfg *skill.ActionConfig) error {
	if timing != skill.EventBeforeEffect {
		return fmt.Errorf("最大生命叠加仅支持 EventBeforeEffect 时机")
	}
	if err := cfg.Require(skill.ParamHPRatio); err != nil {
		return err
	}
	if cfg.Param(skill.ParamHPRatio) <= 0 {
		return fmt.Errorf("最大生命千分比 hp_ratio 须为正")
	}
	return nil
}

// Apply 按目标最大生命千分比增加本次结算的 Amount。
func (AddTargetMaxHP) Apply(c skill.Context, _ skill.Unit) {
	c.SetAmount(c.GetAmount() + skill.ScalePermille(c.TargetUnit().MaxHP(), c.ActionCfg().Param(skill.ParamHPRatio)))
}
