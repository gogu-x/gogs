// Package runtime 提供统一的技能就绪、来源持有、冷却状态、联动绑定与核心积攒条件检测行为。
package runtime

import (
	"github.com/gogu-x/gogs/battle/battle/internal/condition/param"
	"github.com/gogu-x/gogs/battle/battle/internal/skill"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
)

// Ready 判断持有者存活且当前技能冷却就绪。
type Ready struct{}

// Match 检查持有者存活且技能可用。
func (Ready) Match(c skill.Context, _ param.Args) bool { return c.Ready() }

// HasSource 判断持有者是否携带本次事件的来源技能。
type HasSource struct{}

// Match 检查持有者是否拥有 SourceID 对应技能。
func (HasSource) Match(c skill.Context, _ param.Args) bool { return c.Has(c.GetSourceID()) }

// OtherCooldown 判断持有者是否存在其他处于冷却中的主动技能。
type OtherCooldown struct{}

// Match 检查除当前技能外是否存在剩余冷却最长的主动技能。
func (OtherCooldown) Match(c skill.Context, _ param.Args) bool {
	id, _ := c.LongestCooldown(c.OwnerUnit(), c.CurrentSkillID())
	return id != ""
}

// Linked 判断当前技能是否绑定了指定时机的联动技能。
type Linked struct{}

// Match 检查指定时机是否存在可触发的联动订阅。
func (Linked) Match(c skill.Context, p param.Args) bool {
	return c.Linked(skill.EventType(p.Ref)) != 0
}

// CoreCheck 统一判断核心携带或核心积攒未满。
type CoreCheck struct {
	RequireRoom bool // true 表示积攒未满，false 表示仅检查携带核心。
}

// Match 读取指定核心的当前积攒值与阈值进行判定。
func (cc CoreCheck) Match(c skill.Context, p param.Args) bool {
	current, threshold := c.Charge(pb.EffectType(p.Ref))
	if cc.RequireRoom {
		return current < threshold
	}
	return threshold > 0
}
