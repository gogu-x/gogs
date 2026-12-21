// Package cooldown 提供统一的冷却缩减与队友冷却共享效果行为。
package cooldown

import "github.com/gogu-x/gogs/battle/battle/internal/skill"

// ShortenLongest 缩短持有者剩余冷却最长的主动技能，并在前后派发联动。
type ShortenLongest struct{}

// Apply 查找最长冷却技能，触发前置修正与共享联动后缩短冷却。
func (ShortenLongest) Apply(c skill.Context) {
	id, _ := c.LongestCooldown(c.OwnerUnit(), c.CurrentSkillID())
	if id == "" {
		return
	}
	c.SetDuration(c.Params()[0])
	c.Emit(skill.EventBeforeEffect)
	shared := c.Emit(skill.EventShareCooldown)
	c.Shorten(c.OwnerUnit(), id, c.GetDuration())
	if mod := c.Linked(skill.EventBeforeEffect); mod != 0 && c.GetDuration() != c.Params()[0] {
		c.NoticeAs(c.OwnerUnit(), mod)
	}
	if shared != 0 && c.Solo() {
		c.NoticeAs(c.OwnerUnit(), shared)
	}
}

// ShareCooldown 组队时缩短队友最长冷却技能，单人时将额外减冷却叠加到自身。
type ShareCooldown struct{}

// Apply 执行队友冷却共享或单人减冷却加成。
func (ShareCooldown) Apply(c skill.Context) {
	if c.Solo() {
		c.SetDuration(c.GetDuration() + c.Params()[1])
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
		c.Shorten(target, skillID, c.Params()[0])
	}
}
