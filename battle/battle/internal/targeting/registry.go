// Package targeting 汇总各类独立目标选择行为包并对外提供统一注册表。
package targeting

import (
	"github.com/gogu-x/gogs/battle/battle/internal/skill"
	"github.com/gogu-x/gogs/battle/battle/internal/targeting/allylowest"
	"github.com/gogu-x/gogs/battle/battle/internal/targeting/enemy"
	"github.com/gogu-x/gogs/battle/battle/internal/targeting/healing"
	"github.com/gogu-x/gogs/battle/battle/internal/targeting/self"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
)

// Selector 是单个目标选择行为包的统一接口。
type Selector interface {
	Select(skill.TargetQuery) []skill.UnitView
}

// SelectorFunc 使用函数实现目标选择器。
type SelectorFunc func(skill.TargetQuery) []skill.UnitView

// Select 按目标规则选取符合条件的单位视图。
func (f SelectorFunc) Select(q skill.TargetQuery) []skill.UnitView { return f(q) }

// Registry 按目标规则分发到各独立目标选择行为包。
type Registry map[pb.TargetRule]Selector

// Select 按目标规则选取符合条件的单位编号。
func (r Registry) Select(q skill.TargetQuery) []string {
	selector := r[q.Rule]
	if selector == nil {
		return nil
	}
	selected := selector.Select(q)
	ids := make([]string, 0, len(selected))
	for _, u := range selected {
		ids = append(ids, u.ID)
	}
	return ids
}

// Default 返回内置目标选择策略注册表。
func Default() Registry {
	return Registry{
		pb.TargetRule_TARGET_RULE_SELF:           self.Selector{},
		pb.TargetRule_TARGET_RULE_ENEMY_SINGLE:   enemy.Single{},
		pb.TargetRule_TARGET_RULE_ENEMY_ALL:      enemy.All{},
		pb.TargetRule_TARGET_RULE_ALLY_LOWEST_HP: allylowest.Selector{},
	}
}

// OrderHealing 按实回量降序排列直接治疗联动目标。
func OrderHealing(amounts []int64, less func(i, j int) bool) []int {
	return healing.Order(amounts, less)
}
