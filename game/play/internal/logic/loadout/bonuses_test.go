package loadout

import (
	"math"
	"testing"
)

// TestAddSkill 验证无效技能不会写入，重复技能沿用最先加入的等级。
func TestAddSkill(t *testing.T) {
	var bonuses Bonuses
	bonuses.AddSkill(0, 12)
	bonuses.AddSkill(1101, 0)
	if len(bonuses.Skills) != 0 {
		t.Fatalf("无效技能被写入快照 %+v", bonuses)
	}
	bonuses.AddSkill(3, 3)
	bonuses.AddSkill(1101, 9)
	bonuses.AddSkill(3, 20)
	skills := bonuses.Skills
	if len(skills) != 2 || skills[0].GetSkillConfigId() != 3 || skills[0].GetLevel() != 3 ||
		skills[1].GetSkillConfigId() != 1101 || skills[1].GetLevel() != 9 {
		t.Fatalf("技能顺序或等级错误 %+v", bonuses)
	}
}

// TestAddBuffs 验证相同编号累加、溢出保护、零值过滤、稳定排序和来源数据隔离。
func TestAddBuffs(t *testing.T) {
	source := map[int32]int64{202: 5, 101: 20, 201: 0}
	var bonuses Bonuses
	bonuses.AddBuffs(source)
	bonuses.AddBuffs(map[int32]int64{202: 8, 101: math.MaxInt64})
	got := PackBuffs(bonuses.Buffs)
	if len(got) != 2 || got[0].GetBuffId() != 101 || got[0].GetValue() != math.MaxInt64 ||
		got[1].GetBuffId() != 202 || got[1].GetValue() != 13 {
		t.Fatalf("属性汇总错误: %v", got)
	}
	if source[101] != 20 || source[202] != 5 {
		t.Fatalf("来源数据被改写: %v", source)
	}
}
