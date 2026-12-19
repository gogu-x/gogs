package loadout

import (
	"math"
	"testing"
)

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
