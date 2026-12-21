package glconf

import (
	"fmt"
	"sync/atomic"
)

const (
	SkillBasic   int32 = 1
	SkillActive  int32 = 2
	SkillPassive int32 = 3
)

// SkillRuleRows 对应一个技能档位按引用顺序组装的全部只读触发规则。
type SkillRuleRows struct {
	Triggers []SkillTriggerRows
	Invalid  string
}

// SkillTriggerRows 保存一条触发规则引用的条件和效果，同一行可被多个档位或规则共用。
type SkillTriggerRows struct {
	Rule       *BattleSkillTriggerCfg
	Conditions []*BattleSkillConditionCfg
	Effects    []*BattleSkillEffectCfg
}

var skillIndex atomic.Pointer[map[int32]*SkillRuleRows]

// skillBases 按技能编号保存编号最小的档位，供来源校验和展示读取技能的共有属性。
var skillBases atomic.Pointer[map[int32]*BattleSkillCfg]

// GetBattleSkillBySkillID 按技能编号返回该技能编号最小的档位；同一技能各档位的类型、积攒类型和释放规则相同。
func GetBattleSkillBySkillID(skillID int32) *BattleSkillCfg {
	if v := skillBases.Load(); v != nil {
		return (*v)[skillID]
	}
	return nil
}

// GetSkillRules 按技能档位编号读取一次发布的引用快照，调用方只在编译时读取，不就地修改。
func GetSkillRules(id int32) *SkillRuleRows {
	if v := skillIndex.Load(); v != nil {
		return (*v)[id]
	}
	return nil
}

// indexSkillRules 在技能主表或任一明细表更新后重建索引。触发、条件和效果的顺序完全由引用列表决定。
func indexSkillRules(*CsvConf) {
	index := make(map[int32]*SkillRuleRows)
	bases := make(map[int32]*BattleSkillCfg)
	for _, skill := range GetAllBattleSkillCfg() {
		if base := bases[skill.SkillID]; base == nil || skill.CfgID < base.CfgID {
			bases[skill.SkillID] = skill
		}
		rows := &SkillRuleRows{}
		index[skill.CfgID] = rows
		for _, tid := range skill.TriggerIDs {
			trigger := GetBattleSkillTriggerCfg(tid)
			if trigger == nil {
				rows.Invalid = fmt.Sprintf("引用的触发规则 %d 不存在", tid)
				break
			}
			entry := SkillTriggerRows{Rule: trigger}
			for _, cid := range trigger.ConditionIDs {
				condition := GetBattleSkillConditionCfg(cid)
				if condition == nil {
					rows.Invalid = fmt.Sprintf("触发规则 %d 引用的条件 %d 不存在", tid, cid)
					break
				}
				entry.Conditions = append(entry.Conditions, condition)
			}
			for _, eid := range trigger.EffectIDs {
				effect := GetBattleSkillEffectCfg(eid)
				if effect == nil {
					rows.Invalid = fmt.Sprintf("触发规则 %d 引用的效果 %d 不存在", tid, eid)
					break
				}
				entry.Effects = append(entry.Effects, effect)
			}
			if rows.Invalid != "" {
				break
			}
			rows.Triggers = append(rows.Triggers, entry)
		}
	}
	skillIndex.Store(&index)
	skillBases.Store(&bases)
}

// GetSoulJadeSkillID 按魂玉等级返回其固定战斗被动的技能档位编号，等级超出配置或魂玉不存在时返回 0。
func GetSoulJadeSkillID(jadeID, level int32) int32 {
	ids := GetSoulJadeCfgNoErr(jadeID).GetLevelSkillIDs()
	if level < 1 || int(level) > len(ids) {
		return 0
	}
	return ids[level-1]
}

// GetBattleSkillIDOf 返回技能档位所属的技能编号，档位不存在时返回 0。
func GetBattleSkillIDOf(id int32) int32 {
	if cfg := GetBattleSkillCfgNoErr(id); cfg != nil {
		return cfg.SkillID
	}
	return 0
}
