// Package self 实现选取施法者自身的目标策略。
package self

import "github.com/gogu-x/gogs/battle/battle/internal/skill"

// Selector 选取施法者自身。
type Selector struct{}

// Select 选取存活的施法单位自身。
func (Selector) Select(query skill.TargetQuery) []skill.UnitView {
	if query.Actor.Alive {
		return []skill.UnitView{query.Actor}
	}
	return nil
}
