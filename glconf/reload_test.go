package glconf

import (
	"sync/atomic"
	"testing"
)

// TestGMReloadReaders 验证允许通过 GM 重载的五张表在发布新快照时均可并发查询。
func TestGMReloadReaders(t *testing.T) {
	checkReloadReaders(t, &csvItemCfg, &ItemCfg{CfgID: 1}, GetItemCfg, GetItemCfgNoErr, GetAllItemCfg, GetItemCfgInterface)
	checkReloadReaders(t, &csvEquipmentSlotCfg, &EquipmentSlotCfg{CfgID: 1}, GetEquipmentSlotCfg, GetEquipmentSlotCfgNoErr, GetAllEquipmentSlotCfg, GetEquipmentSlotCfgInterface)
	checkReloadReaders(t, &csvBattleEquipCfg, &BattleEquipCfg{CfgID: 1}, GetBattleEquipCfg, GetBattleEquipCfgNoErr, GetAllBattleEquipCfg, GetBattleEquipCfgInterface)
	checkReloadReaders(t, &csvBattleStatusCfg, &BattleStatusCfg{CfgID: 1}, GetBattleStatusCfg, GetBattleStatusCfgNoErr, GetAllBattleStatusCfg, GetBattleStatusCfgInterface)
	checkReloadReaders(t, &csvActvOnlineCfg, &ActvOnlineCfg{ID: 1}, GetActvOnlineCfg, GetActvOnlineCfgNoErr, GetAllActvOnlineCfg, GetActvOnlineCfgInterface)
}

// checkReloadReaders 交替发布两份只读表，每次查询都应返回其中一份的记录。
func checkReloadReaders[T any](t *testing.T, current *atomic.Value, first *T,
	get, getNoErr func(int32) *T, all func() []*T, lookup func(int32) any,
) {
	t.Helper()
	previous, _ := current.Load().(*CsvConf)
	defer current.Store(previous)
	second := *first
	a, err := newConfigForTest(first, []any{first})
	if err != nil {
		t.Fatal(err)
	}
	b, err := newConfigForTest(first, []any{&second})
	if err != nil {
		t.Fatal(err)
	}
	current.Store(a)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 2000 {
			current.Store(b)
			current.Store(a)
		}
	}()
	defer func() { <-done }()
	valid := func(row any) bool { return row == first || row == &second }
	for range 2000 {
		rows := all()
		if len(rows) != 1 || !valid(rows[0]) || !valid(get(1)) || !valid(getNoErr(1)) || !valid(lookup(1)) {
			t.Fatalf("%T 重载期间返回了无效记录", first)
		}
	}
}
