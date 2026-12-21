// Package enemy 实现敌方单体与敌方全体的目标选择策略。
package enemy

import (
	"sort"

	"github.com/gogu-x/gogs/battle/battle/internal/skill"
)

// All 选取全部存活敌方单位。
type All struct{}

// Single 选取排序最靠前的单个存活敌方单位。
type Single struct{}

// Select 按站位顺序选取存活敌方单位。
func (All) Select(query skill.TargetQuery) []skill.UnitView {
	selected := make([]skill.UnitView, 0)
	for _, u := range query.Units {
		if u.Alive && u.Team != query.Actor.Team {
			selected = append(selected, u)
		}
	}
	order(selected)
	return selected
}

// Select 选取排序最靠前的存活敌方单位。
func (Single) Select(query skill.TargetQuery) []skill.UnitView {
	selected := (All{}).Select(query)
	if len(selected) > 1 {
		return selected[:1]
	}
	return selected
}

// order 按站位和单位编号稳定排列目标视图。
func order(units []skill.UnitView) {
	sort.Slice(units, func(i, j int) bool {
		if units[i].Position != units[j].Position {
			return units[i].Position < units[j].Position
		}
		return units[i].ID < units[j].ID
	})
}
