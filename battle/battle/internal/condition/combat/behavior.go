// Package combat 提供统一的战斗事件布尔标记、无条件放行与数值比较条件检测行为。
package combat

import (
	"github.com/gogu-x/gogs/battle/battle/internal/condition/param"
	"github.com/gogu-x/gogs/battle/battle/internal/skill"
)

// Always 无附加条件，始终返回 true。
type Always struct{}

// Match 恒返回 true。
func (Always) Match(_ skill.Context, _ param.Args) bool { return true }

// FlagKind 指定要读取的当次战斗结算布尔标记。
type FlagKind uint8

const (
	FlagCounter   FlagKind = iota // 反击。
	FlagCritical                  // 本次普攻暴击。
	FlagForced                    // 已使用强制暴击。
	FlagBlocked                   // 已格挡。
	FlagBroken                    // 护盾被击破。
	FlagDispelled                 // 驱散成功。
	FlagImmune                    // 目标免控。
	FlagOnDeath                   // 处于死亡阶段。
	FlagHasHeal                   // 当前施法含治疗。
)

// Flag 统一判定当次战斗事件中的各类布尔状态标记。
type Flag struct {
	Kind FlagKind
}

// Match 读取指定战斗标记并返回结果。
func (f Flag) Match(c skill.Context, _ param.Args) bool {
	switch f.Kind {
	case FlagCounter:
		return c.IsCounter()
	case FlagCritical:
		return c.Critical()
	case FlagForced:
		return c.Forced()
	case FlagBlocked:
		return c.IsBlocked()
	case FlagBroken:
		return c.IsBroken()
	case FlagDispelled:
		return c.IsDispelled()
	case FlagImmune:
		return c.IsImmune()
	case FlagOnDeath:
		return c.CurrentStage() == skill.PhaseDied
	case FlagHasHeal:
		return c.SkillHasHeal()
	default:
		return false
	}
}

// NumberKind 指定要比较的结算数值或技能计数来源。
type NumberKind uint8

const (
	NumberAmount      NumberKind = iota // 本次结算数值。
	NumberDuration                      // 状态剩余持续时间。
	NumberCount                         // 本技能累计计数。
	NumberTargetCount                   // 当前目标累计计数。
)

// Number 统一比较结算数值、持续时间与技能计数。
type Number struct {
	Kind NumberKind
}

// Match 读取指定数值并与配置阈值比较。
func (n Number) Match(c skill.Context, p param.Args) bool {
	switch n.Kind {
	case NumberAmount:
		return p.Number(c.GetAmount())
	case NumberDuration:
		return p.Number(c.GetDuration())
	case NumberCount:
		return p.Number(c.Count())
	case NumberTargetCount:
		return p.Number(c.TargetCount())
	default:
		return false
	}
}
