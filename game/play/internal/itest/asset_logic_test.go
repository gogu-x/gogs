package itest

import (
	"math"
	"testing"

	assetlogic "github.com/gogu-x/gogs/game/play/internal/logic/asset"
	"github.com/gogu-x/gogs/game/play/internal/player/asset"
	"github.com/gogu-x/gogs/glconf"
)

// TestExchange 验证统一资源兑换的原子校验、同道具收支与溢出处理。
func TestExchange(t *testing.T) {
	m := &asset.Mgr{Assets: map[uint64]int64{1: 10, 2: math.MaxInt64}}
	if m.Exchange(map[uint64]int64{1: 11}, map[uint64]int64{3: 1}) || m.Get(1) != 10 || m.Get(3) != 0 {
		t.Fatal("不能用奖励抵消不足消耗")
	}
	if m.Exchange(map[uint64]int64{1: 1}, map[uint64]int64{2: 1}) || m.Get(1) != 10 {
		t.Fatal("溢出时产生扣除")
	}
	if !m.Exchange(map[uint64]int64{1: 5}, map[uint64]int64{1: 2, 3: 4}) || m.Get(1) != 7 || m.Get(3) != 4 {
		t.Fatal("普通资源收支错误")
	}
	if m.Exchange(map[uint64]int64{1: -1}, nil) || m.Get(1) != 7 {
		t.Fatal("负数消耗改变资源")
	}
}

// TestCheckCosts 验证余额预检不会修改资产，且拒绝非法消耗。
func TestCheckCosts(t *testing.T) {
	m := &asset.Mgr{Assets: map[uint64]int64{1: 10}}
	for _, count := range []int64{-1, 0, 11} {
		if m.CheckCosts(map[uint64]int64{1: count}) {
			t.Fatalf("错误接受消耗 %d", count)
		}
	}
	if !m.CheckCosts(map[uint64]int64{1: 10}) || m.Get(1) != 10 {
		t.Fatal("预检修改余额或错误拒绝足额消耗")
	}
	var empty *asset.Mgr
	if empty.CheckCosts(map[uint64]int64{1: 1}) || !empty.CheckCosts(nil) {
		t.Fatal("空资产检查错误")
	}
}

// TestAssetChangesAndFullSnapshot 验证资源变化只推送变化部分，全量推送包含全部资源，存盘快照不携带变化记录。
func TestAssetChangesAndFullSnapshot(t *testing.T) {
	m := &asset.Mgr{Assets: map[uint64]int64{1: 10, 2: 20}}
	if m.PackChanges() != nil {
		t.Fatal("没有变化时不应推送")
	}
	m.Add(3, 5)
	m.Del(1, 4)
	snapshot := m.DeepCopy()
	changes := m.PackChanges().GetAssets()
	if len(changes) != 2 || changes[0].GetId() != 1 || changes[0].GetCount() != 6 || changes[1].GetId() != 3 || changes[1].GetCount() != 5 {
		t.Fatalf("增量推送错误: %v", changes)
	}
	if m.PackChanges() != nil || snapshot.PackChanges() != nil {
		t.Fatal("变化记录未清空或被复制到存盘快照")
	}
	m.Add(2, 1)
	if all := m.PackAll().GetAssets(); len(all) != 3 || all[1].GetCount() != 21 {
		t.Fatalf("全量推送错误: %v", all)
	}
	if m.PackChanges() != nil {
		t.Fatal("全量推送后应清空变化记录")
	}
}

// TestNewAssetsGrantOnlyNormalResources 验证新玩家只按 ItemCfg 发放普通资源，装备和魂玉不进入公共资源余额。
func TestNewAssetsGrantOnlyNormalResources(t *testing.T) {
	previous := glconf.GetAllItemCfg()
	t.Cleanup(func() { _ = glconf.SetItemCfgForTest(previous) })
	if err := glconf.SetItemCfgForTest([]*glconf.ItemCfg{
		{CfgID: 2001, Type: asset.ItemTypeNormal, InitialCount: 100},
		{CfgID: 3001, Type: asset.ItemTypeNormal},
		{CfgID: 4001, Type: asset.ItemTypeEquipment, InitialCount: 1},
		{CfgID: 5001, Type: asset.ItemTypeSoulJade, InitialCount: 1},
	}); err != nil {
		t.Fatal(err)
	}
	m := assetlogic.New()
	if m.Get(2001) != 100 || m.Get(3001) != 0 || m.Get(4001) != 0 || m.Get(5001) != 0 {
		t.Fatalf("初始资源错误: %v", m.Assets)
	}
	if m.PackChanges() != nil {
		t.Fatal("初始发放不应产生待推送变化")
	}
}
