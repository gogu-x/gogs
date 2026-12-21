// Package window 提供统一的配合窗口、共享保护期、施法配对与归墟印记条件检测行为。
package window

import (
	"github.com/gogu-x/gogs/battle/battle/internal/condition/param"
	"github.com/gogu-x/gogs/battle/battle/internal/skill"
)

// Within 判断当前是否处于技能级或目标级配合时间窗口内。
type Within struct {
	ByTarget bool
}

// Match 检查配合窗口是否仍然有效。
func (w Within) Match(c skill.Context, _ param.Args) bool { return c.WithinWindow(w.ByTarget) }

// NotProtected 判断目标上的共享保护期是否已结束。
type NotProtected struct{}

// Match 检查目标当前未处于保护期。
func (NotProtected) Match(c skill.Context, _ param.Args) bool { return !c.Protected() }

// CastPair 判断窗口内是否存在可配对的不同技能施法记录。
type CastPair struct{}

// Match 检查是否存在有效施法配对。
func (CastPair) Match(c skill.Context, _ param.Args) bool { return c.FindCastPartner() >= 0 }

// MarkCheck 指定印记检测方式。
type MarkCheck uint8

const (
	MarkExists       MarkCheck = iota // 存在印记记录。
	MarkOwnHits                       // 印记自身命中次数满足阈值。
	MarkContributors                  // 印记不同命中者数量满足阈值。
)

// Mark 统一处理印记存在性、自身命中数与不同命中者数检测。
type Mark struct {
	Check MarkCheck
}

// Match 读取当前印记记录并执行指定检测。
func (m Mark) Match(c skill.Context, p param.Args) bool {
	record := skill.CurrentMark(c.CurrentAura())
	if record == nil {
		return false
	}
	switch m.Check {
	case MarkExists:
		return true
	case MarkOwnHits:
		return p.Number(record.OwnHits)
	case MarkContributors:
		return p.Number(int64(len(record.Contributors)))
	default:
		return false
	}
}
