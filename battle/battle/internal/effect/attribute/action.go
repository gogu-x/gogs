package attribute

import (
	"fmt"

	"github.com/gogu-x/gogs/battle/battle/internal/skill"
)

// check 要求 value 非零、duration_ms 为正。
func check(cfg *skill.ActionConfig) error {
	if err := cfg.Require("value", "duration_ms"); err != nil {
		return err
	}
	if cfg.Param("value") == 0 || cfg.Param("duration_ms") <= 0 {
		return fmt.Errorf("属性增减值不能为零，持续时间须为正")
	}
	return nil
}

// Attack 限时增减目标攻击力，value 为负时降低。
type Attack struct{}

// Check 校验攻击增减的参数。
func (Attack) Check(cfg *skill.ActionConfig) error { return check(cfg) }

// Apply 为目标附加攻击增减。
func (Attack) Apply(c skill.Context, target skill.Unit) {
	cfg := c.ActionCfg()
	c.Buff(target, cfg.Param("duration_ms"), skill.AttributeModifier{AttackFlat: cfg.Param("value")})
}

// Defense 限时增减目标防御力，value 为负时降低。
type Defense struct{}

// Check 校验防御增减的参数。
func (Defense) Check(cfg *skill.ActionConfig) error { return check(cfg) }

// Apply 为目标附加防御增减。
func (Defense) Apply(c skill.Context, target skill.Unit) {
	cfg := c.ActionCfg()
	c.Buff(target, cfg.Param("duration_ms"), skill.AttributeModifier{DefenseFlat: cfg.Param("value")})
}

// Speed 限时增减目标速度，value 为负时降低。
type Speed struct{}

// Check 校验速度增减的参数。
func (Speed) Check(cfg *skill.ActionConfig) error { return check(cfg) }

// Apply 为目标附加速度增减。
func (Speed) Apply(c skill.Context, target skill.Unit) {
	cfg := c.ActionCfg()
	c.Buff(target, cfg.Param("duration_ms"), skill.AttributeModifier{SpeedFlat: cfg.Param("value")})
}
