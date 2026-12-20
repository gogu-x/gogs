// Package loadout 定义养成模块按需提供的战斗加成。
package loadout

import (
	"math"
	"slices"

	"github.com/gogu-x/gogs/pb/cspb/pb_battle"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
)

// Bonuses 只保存本次查询的结果，技能顺序决定同编号技能的优先级。
type Bonuses struct {
	Buffs         map[int32]int64
	ActiveSkills  []*pb_battle.RoleSkill
	PassiveIDs    []int32
	PassiveLevels map[int32]int32
}

// AddPassive 按来源顺序记录被动和等级，相同编号只保留首次加入的等级。
func (b *Bonuses) AddPassive(id, level int32) {
	if id <= 0 || level <= 0 || b.PassiveLevels[id] > 0 {
		return
	}
	if b.PassiveLevels == nil {
		b.PassiveLevels = make(map[int32]int32)
	}
	b.PassiveIDs = append(b.PassiveIDs, id)
	b.PassiveLevels[id] = level
}

// AddBuff 按词条编号累加数值，正向溢出时保留上限交给战斗属性计算器校验。
func (b *Bonuses) AddBuff(id int32, value int64) {
	if value == 0 {
		return
	}
	if b.Buffs == nil {
		b.Buffs = make(map[int32]int64)
	}
	if value > 0 && b.Buffs[id] > math.MaxInt64-value {
		b.Buffs[id] = math.MaxInt64
		return
	}
	b.Buffs[id] += value
}

// AddBuffs 合并一组属性词条，保持配置表和来源模块的原始数据不变。
func (b *Bonuses) AddBuffs(buffs map[int32]int64) {
	for id, value := range buffs {
		b.AddBuff(id, value)
	}
}

// PackBuffs 将非零词条按编号升序打包为独立的协议数据。
func PackBuffs(buffs map[int32]int64) []*pb_common.BuffValue {
	ids := make([]int32, 0, len(buffs))
	for id, value := range buffs {
		if value != 0 {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	result := make([]*pb_common.BuffValue, 0, len(ids))
	for _, id := range ids {
		result = append(result, &pb_common.BuffValue{BuffId: id, Value: buffs[id]})
	}
	return result
}
