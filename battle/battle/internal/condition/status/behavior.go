// Package status 提供统一的状态类型、属性负面修正、周期伤害、层数与暂缓伤害条件检测行为。
package status

import (
	"github.com/gogu-x/gogs/battle/battle/internal/condition/param"
	"github.com/gogu-x/gogs/battle/battle/internal/skill"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
)

// HasKind 判断目标是否持有配置引用（Ref）指定的控制状态类型。
type HasKind struct{}

// Match 检查目标是否存在指定类型的状态。
func (HasKind) Match(c skill.Context, p param.Args) bool {
	target := c.TargetUnit()
	return target != nil && target.MatchStatus(func(kind pb.StatusType, _ skill.AttributeModifier) bool {
		return kind == pb.StatusType(p.Ref)
	})
}

// AttrField 指定要检测的负面属性修正字段。
type AttrField uint8

const (
	AttrSpeed   AttrField = iota // 减速（属性状态且 SpeedFlat < 0）。
	AttrDefense                  // 减防（DefenseFlat < 0）。
)

// AttrNegative 统一判断目标是否受到速度降低或防御降低状态影响。
type AttrNegative struct {
	Field AttrField
}

// Match 按指定属性字段检测目标是否存在负面属性修正状态。
func (a AttrNegative) Match(c skill.Context, _ param.Args) bool {
	target := c.TargetUnit()
	if target == nil {
		return false
	}
	return target.MatchStatus(func(kind pb.StatusType, mod skill.AttributeModifier) bool {
		switch a.Field {
		case AttrSpeed:
			return skill.IsSlowedStatus(kind, mod.SpeedFlat)
		case AttrDefense:
			return mod.DefenseFlat < 0
		default:
			return false
		}
	})
}

// PeriodicDOT 判断来源状态是否为周期性持续伤害。
type PeriodicDOT struct{}

// Match 检查事件关联状态是否为带周期的 DOT。
func (PeriodicDOT) Match(c skill.Context, _ param.Args) bool {
	kind, _, interval := c.EventStatus()
	return kind == pb.StatusType_STATUS_TYPE_DOT && interval > 0
}

// ControlApplied 判断本次是否新增了控制状态。
type ControlApplied struct{}

// Match 检查上下文是否标记新增控制。
func (ControlApplied) Match(c skill.Context, _ param.Args) bool { return c.ControlApplied() }

// FullStacks 判断来源状态是否已达到最大叠层。
type FullStacks struct{}

// Match 检查当前光环层数是否达到上限。
func (FullStacks) Match(c skill.Context, _ param.Args) bool {
	a := c.CurrentAura()
	return a != nil && a.MaxStacks > 0 && a.Count >= a.MaxStacks
}

// Metric 指定要比较的状态数值指标。
type Metric uint8

const (
	MetricStacks         Metric = iota // 状态当前层数。
	MetricWoundTicks                   // 暂缓伤害剩余跳数。
	MetricWoundCancelled               // 暂缓伤害已抵消次数。
)

// Number 统一比较状态层数、暂缓剩余跳数或已抵消次数。
type Number struct {
	Metric Metric
}

// Match 读取指定状态指标并与配置阈值比较。
func (n Number) Match(c skill.Context, p param.Args) bool {
	a := c.CurrentAura()
	if a == nil {
		return false
	}
	switch n.Metric {
	case MetricStacks:
		return p.Number(a.Count)
	case MetricWoundTicks:
		return a.Wound != nil && p.Number(a.Wound.Ticks)
	case MetricWoundCancelled:
		return a.Wound != nil && p.Number(a.Wound.Cancelled)
	default:
		return false
	}
}
