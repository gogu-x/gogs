// Package allylowest 实现选取生命比例最低友方的目标策略。
package allylowest

import (
	"sort"

	"github.com/gogu-x/gogs/battle/battle/internal/skill"
)

// Selector 选取生命比例最低的存活友方单位。
type Selector struct{}

// Select 选取生命比例最低的友方目标，比例相同时按站位与编号排序。
func (Selector) Select(query skill.TargetQuery) []skill.UnitView {
	selected := make([]skill.UnitView, 0)
	for _, u := range query.Units {
		if u.Alive && u.Team == query.Actor.Team {
			selected = append(selected, u)
		}
	}
	sort.Slice(selected, func(i, j int) bool {
		left, right := selected[i], selected[j]
		if left.HP*right.MaxHP != right.HP*left.MaxHP {
			return left.HP*right.MaxHP < right.HP*left.MaxHP
		}
		if left.Position != right.Position {
			return left.Position < right.Position
		}
		return left.ID < right.ID
	})
	if len(selected) > 1 {
		return selected[:1]
	}
	return selected
}
