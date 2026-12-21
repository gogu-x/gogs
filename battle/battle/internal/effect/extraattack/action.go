package extraattack

import (
	"fmt"

	"github.com/gogu-x/gogs/battle/battle/internal/skill"
)

// Action 对目标追加一次攻击：coefficient 为攻防差千分比，crit 为 1 时可以暴击，为 0 时只浮动不暴击。
type Action struct{}

// Check 要求系数为正、crit 只取 0 或 1。
func (Action) Check(cfg *skill.ActionConfig) error {
	if err := cfg.Require("coefficient", "crit"); err != nil {
		return err
	}
	if cfg.Param("coefficient") <= 0 || cfg.Param("crit") < 0 || cfg.Param("crit") > 1 {
		return fmt.Errorf("追加攻击系数须为正，crit 只能为 0 或 1")
	}
	return nil
}

// Apply 结算追加攻击。
func (Action) Apply(c skill.Context, target skill.Unit) {
	cfg := c.ActionCfg()
	c.Attack(target, cfg.Param("coefficient"), cfg.Param("crit") == 1)
}
