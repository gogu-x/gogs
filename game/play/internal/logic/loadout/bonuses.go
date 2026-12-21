// Package loadout 定义养成模块按需提供的战斗加成。
package loadout

import (
	"math"
	"slices"

	"github.com/gogu-x/gogs/glconf"
	"github.com/gogu-x/gogs/pb/cspb/pb_battle"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
)

// Bonuses 只保存本次查询的结果，技能顺序决定同编号技能的优先级。
type Bonuses struct {
	Buffs  map[int32]int64
	Skills []*pb_battle.RoleSkill
}

// ValidSkill 校验技能档位存在且类型符合来源要求。等级由来源模块换算为档位编号，level 只要求为正。
func ValidSkill(id, level, skillType int32) bool {
	cfg := glconf.GetBattleSkillCfgNoErr(id)
	return id > 0 && cfg != nil && cfg.SkillType == skillType && level > 0
}

// AddSkill 按来源顺序记录技能档位，同一技能的多个档位只保留首次加入的一个。
func (b *Bonuses) AddSkill(id, level int32) {
	if id <= 0 || level <= 0 {
		return
	}
	skillID := glconf.GetBattleSkillIDOf(id)
	for _, skill := range b.Skills {
		if prev := skill.GetSkillConfigId(); prev == id || skillID != 0 && glconf.GetBattleSkillIDOf(prev) == skillID {
			return
		}
	}
	b.Skills = append(b.Skills, &pb_battle.RoleSkill{SkillConfigId: id, Level: level})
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
