// Package event 定义触发器读取的战斗事件快照，不持有可修改的战斗单位。
package event

import pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"

// Kind 与 BattlePassiveCfg.TriggerEvent 的配置编号对应。
type Kind int32

const (
	Attack        Kind = iota + 1 // 一次行动结算完所有目标，且至少有一次有效命中。
	Damaged                       // 目标实际受到伤害。
	Critical                      // 攻击者打出暴击并造成伤害。
	Heal                          // 目标实际恢复生命。
	Death                         // 目标的生命从正数降到零。
	StatusApplied                 // 目标获得或刷新状态。
	Passive                       // 核心被动触发。
)

// Relation 表示事件中的单位相对于被动持有者的关系。
type Relation int32

const (
	Self  Relation = iota + 1 // 被动持有者自己。
	Ally                      // 同阵营的其他单位。
	Enemy                     // 敌对阵营的单位。
)

// Unit 只保留事件发生时的实例编号和阵营。
type Unit struct {
	ID   string
	Team pb.BattleTeam
}

// Matches 判断事件中的单位 subject 与被动持有者 owner 是否符合指定关系。
func (r Relation) Matches(owner, subject Unit) bool {
	// 缺少被动持有者时，无法确定从谁的角度判断敌我。
	if owner.ID == "" {
		return false
	}

	// 事件中没有提供要检查的单位时，任何关系都不成立。
	if subject.ID == "" {
		return false
	}

	// 按配置选择要检查的关系，例如“敌方回血”要求接受治疗的单位属于敌方。
	switch r {
	case Self:
		// 自身要求两个单位的战斗实例编号相同。
		return owner.ID == subject.ID
	case Ally:
		// 友方必须和被动持有者属于同一阵营。
		if owner.Team != subject.Team {
			return false
		}
		// “其他友方”还要排除被动持有者自己。
		return owner.ID != subject.ID
	case Enemy:
		// 敌方必须和被动持有者分属不同阵营。
		return owner.Team != subject.Team
	default:
		// 未知的关系配置不能触发被动。
		return false
	}
}

// Context 在结算点记录事件。一次攻击可命中多名目标，单次伤害或治疗只记录实际生命变化。
type Context struct {
	Kind           Kind   // 本次发生的事件，如攻击、受伤或回血。
	Source         Unit   // 发起事件的单位，如攻击者或施加状态的单位。
	Target         Unit   // 接受效果的单位，如受伤者或接受治疗的单位。
	SkillID        string // 产生本次事件的技能编号。
	StatusID       string // 关联的状态编号，如持续伤害的来源状态。
	Amount         int64  // 实际扣除或恢复的生命值，两者都用正数表示。
	TargetHP       int64  // 本次结算后的生命值，后续被动改变血量不会影响这个快照。
	TargetMaxHP    int64  // 本次结算时目标的生命上限。
	Critical       bool   // 本次伤害是否暴击。
	Hits           int    // 原技能在本次行动中实际造成普通伤害的目标数量。
	PassiveID      int32  // 本次触发的核心被动编号。
	PassiveCount   int32  // 持有者在本场战斗中触发该核心被动的累计次数。
	TargetDebuffed bool   // 计算核心伤害前，目标是否已有减速、眩晕或沉默。
}
