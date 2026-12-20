package loadout

import (
	"maps"
	"math"
	"slices"
	"testing"
)

// TestAddPassive 验证未佩戴时不分配等级表，重复被动沿用最先加入的等级。
func TestAddPassive(t *testing.T) {
	var bonuses Bonuses
	bonuses.AddPassive(0, 12)
	bonuses.AddPassive(1101, 0)
	if bonuses.PassiveLevels != nil || len(bonuses.PassiveIDs) != 0 {
		t.Fatalf("无效被动被写入快照 %+v", bonuses)
	}
	bonuses.AddPassive(1101, 3)
	bonuses.AddPassive(1001, 9)
	bonuses.AddPassive(1101, 20)
	if !slices.Equal(bonuses.PassiveIDs, []int32{1101, 1001}) ||
		!maps.Equal(bonuses.PassiveLevels, map[int32]int32{1101: 3, 1001: 9}) {
		t.Fatalf("被动顺序或等级错误 %+v", bonuses)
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
