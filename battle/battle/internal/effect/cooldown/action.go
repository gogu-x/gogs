// Package cooldown 提供统一的冷却缩减与队友冷却共享动作。
package cooldown

import (
	"fmt"

	"github.com/gogu-x/gogs/battle/battle/internal/skill"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
)

// ShortenLongest 缩短持有者剩余冷却最长的主动技能，并在前后派发联动。
type ShortenLongest struct{}

// SelfTargeted 声明该动作操作持有者的技能冷却状态。
func (ShortenLongest) SelfTargeted() bool { return true }

// Check 校验缩短冷却的时机与参数。
func (ShortenLongest) Check(timing skill.EventType, _ pb.TargetRule, cfg *skill.ActionConfig) error {
	if timing != skill.EventActiveCast {
		return fmt.Errorf("缩短最长冷却仅支持 EventActiveCast 时机")
	}
	if err := cfg.Require(skill.ParamReductionMS); err != nil {
		return err
	}
	if cfg.Param(skill.ParamReductionMS) <= 0 {
		return fmt.Errorf("缩减毫秒数 reduction_ms 须为正")
	}
	return nil
}

// Apply 查找最长冷却技能，触发前置修正与共享联动后缩短冷却。
func (ShortenLongest) Apply(c skill.Context, _ skill.Unit) {
	id, _ := c.LongestCooldown(c.OwnerUnit(), c.CurrentSkillID())
	if id == "" {
		return
	}
	base := c.ActionCfg().Param(skill.ParamReductionMS)
	c.SetDuration(base)
	c.Emit(skill.EventBeforeEffect)
	shared := c.Emit(skill.EventShareCooldown)
	c.Shorten(c.OwnerUnit(), id, c.GetDuration())
	if mod := c.Linked(skill.EventBeforeEffect); mod != 0 && c.GetDuration() != base {
		c.NoticeAs(c.OwnerUnit(), mod)
	}
	if shared != 0 && c.Solo() {
		c.NoticeAs(c.OwnerUnit(), shared)
	}
}

// ShareCooldown 组队时缩短队友最长冷却技能，单人时将额外减冷却叠加到自身。
type ShareCooldown struct{}

// SelfTargeted 声明该动作操作队友或自身技能冷却。
func (ShareCooldown) SelfTargeted() bool { return true }

// Check 校验共享冷却的时机与参数。
func (ShareCooldown) Check(timing skill.EventType, _ pb.TargetRule, cfg *skill.ActionConfig) error {
	if timing != skill.EventShareCooldown {
		return fmt.Errorf("共享冷却仅支持 EventShareCooldown 时机")
	}
	if err := cfg.Require(skill.ParamReductionMS, skill.ParamSoloMS); err != nil {
		return err
	}
	if cfg.Param(skill.ParamReductionMS) <= 0 || cfg.Param(skill.ParamSoloMS) <= 0 {
		return fmt.Errorf("缩减毫秒数须为正")
	}
	return nil
}

// Apply 执行队友冷却共享或单人减冷却加成。
func (ShareCooldown) Apply(c skill.Context, _ skill.Unit) {
	cfg := c.ActionCfg()
	if c.Solo() {
		c.SetDuration(c.GetDuration() + cfg.Param(skill.ParamSoloMS))
		return
	}
	var target skill.Unit
	var skillID string
	best := c.Now()
	for _, ally := range c.Allies(c.OwnerUnit()) {
		if candidate, ready := c.LongestCooldown(ally, ""); ready > best {
			target, skillID, best = ally, candidate, ready
		}
	}
	if target != nil && target.Alive() {
		c.Shorten(target, skillID, cfg.Param(skill.ParamReductionMS))
	}
}
