package extraattack

import (
	"fmt"

	"github.com/gogu-x/gogs/battle/battle/internal/skill"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
)

// Action 对目标追加一次攻击：coefficient 为攻防差千分比，crit 为 1 时可以暴击，为 0 时只浮动不暴击。
type Action struct{}

// Check 要求系数为正、crit 只取 0 或 1，可选前后联动标志。
func (Action) Check(_ skill.EventType, _ pb.TargetRule, cfg *skill.ActionConfig) error {
	if err := cfg.Allow([]skill.ParamKey{skill.ParamCoefficient, skill.ParamCrit}, []skill.ParamKey{skill.ParamEmitBefore, skill.ParamEmitAfter}); err != nil {
		return err
	}
	if cfg.Param(skill.ParamCoefficient) <= 0 || cfg.Param(skill.ParamCrit) < 0 || cfg.Param(skill.ParamCrit) > 1 {
		return fmt.Errorf("追加攻击系数须为正，crit 只能为 0 或 1")
	}
	for _, flag := range []skill.ParamKey{skill.ParamEmitBefore, skill.ParamEmitAfter} {
		if v := cfg.Optional(flag, 0); v < 0 || v > 1 {
			return fmt.Errorf("标志参数 %s 只能为 0 或 1", flag)
		}
	}
	return nil
}

// Apply 结算追加攻击，按配置支持前后联动。
func (Action) Apply(c skill.Context, target skill.Unit) {
	cfg := c.ActionCfg()
	coef := cfg.Param(skill.ParamCoefficient)
	var enhanced int32
	if cfg.Optional(skill.ParamEmitBefore, 0) == 1 {
		c.SetAmount(coef)
		enhanced = c.Emit(skill.EventBeforeEffect)
		coef = c.GetAmount()
	}
	c.Attack(target, coef, cfg.Param(skill.ParamCrit) == 1)
	if enhanced != 0 {
		c.NoticeAs(target, enhanced)
	}
	if cfg.Optional(skill.ParamEmitAfter, 0) == 1 {
		c.Emit(skill.EventAfterEffect)
	}
}

// Splash 按站位选取除当前目标外的限定数量敌人结算追加攻击。
type Splash struct{}

// SelfTargeted 声明该动作自行按站位选取其余敌方目标。
func (Splash) SelfTargeted() bool { return true }

// Check 校验溅射目标数、系数与可选暴击标志。
func (Splash) Check(_ skill.EventType, _ pb.TargetRule, cfg *skill.ActionConfig) error {
	if err := cfg.Allow([]skill.ParamKey{skill.ParamTargets, skill.ParamCoefficient}, []skill.ParamKey{skill.ParamCrit}); err != nil {
		return err
	}
	if cfg.Param(skill.ParamTargets) <= 0 || cfg.Param(skill.ParamCoefficient) <= 0 {
		return fmt.Errorf("溅射目标数与系数须为正")
	}
	if crit := cfg.Optional(skill.ParamCrit, 1); crit < 0 || crit > 1 {
		return fmt.Errorf("crit 只能为 0 或 1")
	}
	return nil
}

// Apply 对其余敌方目标逐个结算追加攻击。
func (Splash) Apply(c skill.Context, _ skill.Unit) {
	cfg := c.ActionCfg()
	limit, coef, crit := cfg.Param(skill.ParamTargets), cfg.Param(skill.ParamCoefficient), cfg.Optional(skill.ParamCrit, 1) == 1
	for i, enemy := range c.Enemies(c.TargetUnit(), false) {
		if int64(i) >= limit {
			break
		}
		c.Attack(enemy, coef, crit)
	}
}

// Bounce 从主目标起按三段系数连续弹射攻击，绑定前置强化时优先选低血敌人。
type Bounce struct{}

// SelfTargeted 声明该动作自行编排多段弹射目标并恢复主目标。
func (Bounce) SelfTargeted() bool { return true }

// Check 校验三段弹射系数。
func (Bounce) Check(_ skill.EventType, _ pb.TargetRule, cfg *skill.ActionConfig) error {
	if err := cfg.Require(skill.ParamFirstRatio, skill.ParamSecondRatio, skill.ParamThirdRatio); err != nil {
		return err
	}
	if cfg.Param(skill.ParamFirstRatio) <= 0 || cfg.Param(skill.ParamSecondRatio) <= 0 || cfg.Param(skill.ParamThirdRatio) <= 0 {
		return fmt.Errorf("弹射各段系数须为正")
	}
	return nil
}

// Apply 逐段结算弹射攻击并恢复主目标。
func (Bounce) Apply(c skill.Context, _ skill.Unit) {
	cfg := c.ActionCfg()
	ratios := [3]int64{cfg.Param(skill.ParamFirstRatio), cfg.Param(skill.ParamSecondRatio), cfg.Param(skill.ParamThirdRatio)}
	first := c.TargetUnit()
	targets := append([]skill.Unit{first}, c.Enemies(first, c.Linked(skill.EventBeforeEffect) != 0)...)
	for i, target := range targets {
		if i >= len(ratios) {
			break
		}
		c.SetTargetUnit(target)
		c.SetAmount(ratios[i])
		enhanced := c.Emit(skill.EventBeforeEffect)
		c.Attack(target, c.GetAmount(), true)
		if enhanced != 0 {
			c.NoticeAs(target, enhanced)
		}
	}
	c.SetTargetUnit(first)
	c.Emit(skill.EventAfterEffect)
}
