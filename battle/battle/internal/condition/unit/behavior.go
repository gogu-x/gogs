// Package unit 提供统一的单位存活、生命/伤害比例、受伤与队伍阵营条件检测行为。
package unit

import (
	"github.com/gogu-x/gogs/battle/battle/internal/condition/param"
	"github.com/gogu-x/gogs/battle/battle/internal/skill"
)

// Alive 判断参数引用的单位是否存活。
type Alive struct{}

// Match 检查引用单位非空且存活。
func (Alive) Match(c skill.Context, p param.Args) bool {
	u := p.Unit(c)
	return u != nil && u.Alive()
}

// RatioKind 指定千分比比较的分子与分母来源。
type RatioKind uint8

const (
	RatioCurrentHP  RatioKind = iota // 当前目标 HP / MaxHP。
	RatioSnapshotHP                  // 受击快照 HP / Target.MaxHP。
	RatioDamageHP                    // 本次伤害 Amount / Owner.MaxHP。
)

// Ratio 统一进行血量千分比或伤害占最大生命千分比判定。
type Ratio struct {
	Kind RatioKind
}

// Match 按指定比例类型与配置阈值比较。
func (r Ratio) Match(c skill.Context, p param.Args) bool {
	switch r.Kind {
	case RatioCurrentHP:
		target := c.TargetUnit()
		return target != nil && p.Ratio(target.HP(), target.MaxHP())
	case RatioSnapshotHP:
		return p.Ratio(c.GetHP(), c.TargetUnit().MaxHP())
	case RatioDamageHP:
		return p.Ratio(c.GetAmount(), c.OwnerUnit().MaxHP())
	default:
		return false
	}
}

// HPCross 判断目标生命是否在本次受击中跌破配置千分比阈值。
type HPCross struct{}

// Match 检查受击前不低于阈值且受击后低于阈值。
func (HPCross) Match(c skill.Context, p param.Args) bool {
	maxHP := c.TargetUnit().MaxHP()
	hp := c.GetHP()
	return skill.CompareRatio(hp, maxHP, p.Value, 1000) < 0 && skill.CompareRatio(hp+c.GetAmount(), maxHP, p.Value, 1000) >= 0
}

// Injured 统一判断当前目标或任意友方是否受伤。
type Injured struct {
	AnyAlly bool // true 检查血量最低友方，false 检查当前目标。
}

// Match 检查目标或最低血友方存活且未满血。
func (i Injured) Match(c skill.Context, _ param.Args) bool {
	target := c.TargetUnit()
	if i.AnyAlly {
		target = c.Lowest(nil)
	}
	return target != nil && target.Alive() && target.HP() < target.MaxHP()
}

// TeamCheck 指定队伍与阵营关系判定类型。
type TeamCheck uint8

const (
	TeamSolo           TeamCheck = iota // 当前为单人战斗。
	TeamSoloAtEvent                     // 事件发生时为单人。
	TeamIsOwner                         // 参数引用单位是持有者。
	TeamSameTeam                        // 发起者与持有者同阵营。
	TeamEnemyAvailable                  // 场上存在存活敌方单位。
)

// Team 统一处理单人、阵营归属、持有者一致与存活敌方判定。
type Team struct {
	Check TeamCheck
}

// Match 执行对应的队伍/阵营条件检测。
func (t Team) Match(c skill.Context, p param.Args) bool {
	switch t.Check {
	case TeamSolo:
		return c.Solo()
	case TeamSoloAtEvent:
		return c.IsSoloAtEvent()
	case TeamIsOwner:
		return p.Unit(c) == c.OwnerUnit()
	case TeamSameTeam:
		actor := c.ActorUnit()
		return actor != nil && c.OwnerUnit().SameTeam(actor)
	case TeamEnemyAvailable:
		return len(c.Enemies(nil, true)) > 0
	default:
		return false
	}
}
