package timedbonus

import (
	"fmt"

	"github.com/gogu-x/gogs/battle/battle/internal/skill"
)

type ratio struct{ kind skill.StatusBonus }

// Check 要求 value 和 duration_ms 均为正。
func (ratio) Check(cfg *skill.ActionConfig) error {
	if err := cfg.Require("value", "duration_ms"); err != nil {
		return err
	}
	if cfg.Param("value") <= 0 || cfg.Param("duration_ms") <= 0 {
		return fmt.Errorf("加成数值和持续时间须为正")
	}
	return nil
}

// Apply 为目标附加限时加成。
func (r ratio) Apply(c skill.Context, target skill.Unit) {
	cfg := c.ActionCfg()
	c.GrantBonus(target, cfg.Param("duration_ms"), r.kind, cfg.Param("value"))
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
func (ControlImmunity) Check(cfg *skill.ActionConfig) error {
	if err := cfg.Require("duration_ms"); err != nil {
		return err
	}
	if cfg.Param("duration_ms") <= 0 {
		return fmt.Errorf("持续时间须为正")
	}
	return nil
}

// Apply 为目标附加控制免疫。
func (ControlImmunity) Apply(c skill.Context, target skill.Unit) {
	c.GrantBonus(target, c.ActionCfg().Param("duration_ms"), skill.ControlImmunity, 0)
}
