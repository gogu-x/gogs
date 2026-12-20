package souljade

import (
	"reflect"
	"slices"
	"testing"

	"github.com/gogu-x/gogs/game/play/internal/logic/assets"
	"github.com/gogu-x/gogs/game/play/internal/player"
	"github.com/gogu-x/gogs/game/play/internal/player/asset"
	"github.com/gogu-x/gogs/game/play/internal/player/souljade"
	"github.com/gogu-x/gogs/glconf"
	"github.com/gogu-x/gogs/pb/cspb/pb_battle"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
)

// preserveJadeCatalog 记录当前配置，在测试结束时恢复各表及其索引。
func preserveJadeCatalog(t *testing.T) {
	t.Helper()
	oldBuffs, oldInit, oldItems := glconf.GetAllBuffCfg(), glconf.GetAllLoadoutInitCfg(), glconf.GetAllItemCfg()
	oldJades, oldLevels := glconf.GetAllSoulJadeCfg(), glconf.GetAllSoulJadeLevelCfg()
	oldPassives, oldEffects := glconf.GetAllBattlePassiveCfg(), glconf.GetAllSoulJadeEffectAffixCfg()
	t.Cleanup(func() {
		_ = glconf.SetBuffCfgForTest(oldBuffs)
		_ = glconf.SetLoadoutInitCfgForTest(oldInit)
		_ = glconf.SetItemCfgForTest(oldItems)
		_ = glconf.SetSoulJadeCfgForTest(oldJades)
		_ = glconf.SetBattlePassiveCfgForTest(oldPassives)
		_ = glconf.SetSoulJadeEffectAffixCfgForTest(oldEffects)
		_ = glconf.SetSoulJadeLevelCfgForTest(oldLevels)
	})
}

// newJadePlayer 安装两种有专属的魂玉、各一个可洗单人和组队特效，测试不依赖外部配置库。
func newJadePlayer(t *testing.T) *player.Player {
	t.Helper()
	preserveJadeCatalog(t)
	var buffs []*glconf.BuffCfg
	for i := int32(1); i <= 4; i++ {
		buffs = append(buffs, &glconf.BuffCfg{CfgID: i*100 + 2, Attr: i, ValueType: glconf.BuffValuePermille})
	}
	var levels []*glconf.SoulJadeLevelCfg
	for i := int32(1); i <= 20; i++ {
		levels = append(levels, &glconf.SoulJadeLevelCfg{
			CfgID: i, UpgradeCost: 1, AffixCount: min(4, 1+i/5), UpgradePermille: 2,
			NewAffixPermille: 10 + 2*i, RefineMinPermille: 8 + 2*i, RefineMaxPermille: 16 + 2*i,
			AllowedAttributes: []int32{102, 202, 302, 402},
		})
	}
	var passives []*glconf.BattlePassiveCfg
	for _, id := range []int32{1001, 1002, 1003, 1005, 1006, 1101, 1201, 1202, 2103} {
		passives = append(passives, &glconf.BattlePassiveCfg{
			CfgID: id, TriggerMode: glconf.PassiveTriggerEvent, TriggerEvent: glconf.PassiveEventAttack,
			TriggerRelation: glconf.PassiveRelationSelf, TargetRule: int32(pb_battle.TargetRule_TARGET_RULE_SELF), HealCoefficientPermille: 100,
		})
	}
	var effects []*glconf.SoulJadeEffectAffixCfg
	for id, pool := range map[int32]int32{
		1001: glconf.SoulJadePoolLegacy, 1002: glconf.SoulJadePoolLegacy, 1003: glconf.SoulJadePoolSolo, 2103: glconf.SoulJadePoolTeam,
		1005: glconf.SoulJadePoolBranch, 1006: glconf.SoulJadePoolBranch, 1201: glconf.SoulJadePoolBranch, 1202: glconf.SoulJadePoolBranch,
	} {
		effects = append(effects, &glconf.SoulJadeEffectAffixCfg{CfgID: id, PassiveID: id, RollWeight: 1, Pool: pool})
	}
	for _, err := range []error{
		glconf.SetBuffCfgForTest(buffs),
		glconf.SetLoadoutInitCfgForTest([]*glconf.LoadoutInitCfg{{CfgID: 1, EssenceItemID: 2001, SoulJadeSlotCount: 6}}),
		glconf.SetItemCfgForTest([]*glconf.ItemCfg{{CfgID: 5001, Type: asset.ItemTypeSoulJade}, {CfgID: 5007, Type: asset.ItemTypeSoulJade}}),
		glconf.SetSoulJadeCfgForTest([]*glconf.SoulJadeCfg{
			{CfgID: 5001, InitialAttribute: 202, InitialPermille: 12, InnateEffectID: 1101, BranchA: 1201, BranchB: 1202},
			{CfgID: 5007, InitialAttribute: 402, InitialPermille: 12, InnateEffectID: 1001, BranchA: 1005, BranchB: 1006},
		}),
		glconf.SetBattlePassiveCfgForTest(passives),
		glconf.SetSoulJadeEffectAffixCfgForTest(effects),
		glconf.SetSoulJadeLevelCfgForTest(levels),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	return &player.Player{UID: 1, SoulJadeMgr: souljade.NewEmpty(), AssetMgr: asset.New(map[uint64]int64{2001: 19})}
}

// TestSoulJadeEquipUnique 验证不同款可混搭，同款可入库和原位替换，但不能同时占用多个玉位。
func TestSoulJadeEquipUnique(t *testing.T) {
	p := newJadePlayer(t)
	mgr := p.GetSoulJadeMgr()
	if code := assets.AddItem(p, 5001, 2); code != pb_common.ErrCode_OK {
		t.Fatal(code)
	}
	ids := mgr.SortedItemIDs()
	if len(ids) != 2 || Upgrade(p, ids[0]) != pb_common.ErrCode_OK || Change(p, 6, ids[0]) != pb_common.ErrCode_OK {
		t.Fatal("同款魂玉应能分别持有、升级和镶嵌")
	}
	mgr.AddItem(&souljade.Item{ID: "ice", ConfigID: 5007, Level: 1, Affixes: []*souljade.Affix{{Attribute: 402, Permille: 12}}})
	if code := Change(p, 1, "ice"); code != pb_common.ErrCode_OK {
		t.Fatalf("混搭失败 %v", code)
	}
	before := mgr.DeepCopy()
	for _, slot := range []int32{1, 2} {
		if code := Change(p, slot, ids[1]); code != pb_common.ErrCode_DUPLICATE_JADE || !reflect.DeepEqual(mgr, before) {
			t.Fatalf("玉位 %d 未拦截同款魂玉或修改了原状态 %v", slot, code)
		}
	}
	if code := Change(p, 6, ids[1]); code != pb_common.ErrCode_OK || mgr.SlotItemID(6) != ids[1] || mgr.SlotItemID(1) != "ice" {
		t.Fatalf("原位替换同款魂玉失败 %v", code)
	}
}

// TestSoulJadeProgression 验证正常发放、激活专属、分支解锁和两种定向洗练，升级只增强属性。
func TestSoulJadeProgression(t *testing.T) {
	p := newJadePlayer(t)
	if code := assets.AddItem(p, 5001, 3); code != pb_common.ErrCode_OK {
		t.Fatal(code)
	}
	mgr := p.GetSoulJadeMgr()
	ids := mgr.SortedItemIDs()
	item := mgr.Item(ids[0])
	if len(BattleBonuses(p).PassiveIDs) > 0 || Change(p, 1, ids[0]) != pb_common.ErrCode_OK {
		t.Fatal("未镶嵌就激活专属或镶嵌失败")
	}
	if got := BattleBonuses(p); !slices.Equal(got.PassiveIDs, []int32{1101}) || got.Buffs[202] != 12 {
		t.Fatalf("一级加成错误 %+v", got)
	}
	for level := int32(1); level <= 20; level++ {
		if level > 1 && Upgrade(p, ids[0]) != pb_common.ErrCode_OK {
			t.Fatalf("升至 %d 级失败", level)
		}
		view := BuildData(p).GetItems()[0]
		if len(view.GetAffixes()) != min(4, 1+int(level)/5) || view.GetAffixes()[0].GetPermille() != 10+2*level {
			t.Fatalf("等级或属性错误 %v", view)
		}
		if level >= 5 && (view.GetAffixes()[1].GetAttribute() != 1201 || view.GetAffixes()[1].GetPermille() != 0) {
			t.Fatalf("分支未按配置固定 %v", view)
		}
		want := []int32{102, 202, 302, 402}
		if level >= 10 {
			want = append(want, 1003, 2103)
		}
		if !slices.Equal(view.GetRefineAttributes(), want) {
			t.Fatalf("等级 %d 的可洗范围错误 %v", level, view)
		}
		if level == 10 || level == 15 {
			index := int(level / 5)
			attribute := item.GetAffixes()[index].GetAttribute()
			if code := RefineWithOptions(p, ids[0], ids[index-1], attribute, RefineOptions{Pool: int32(index)}); code != pb_common.ErrCode_OK {
				t.Fatalf("定向洗练失败 %v", code)
			}
		}
	}
	got := BattleBonuses(p.DeepCopy())
	if len(mgr.GetItems()) != 1 || p.GetAssetMgr().Get(2001) != 0 || got.Buffs[202] != 50 ||
		!slices.Equal(got.PassiveIDs, []int32{1101, 1201, 1003, 2103}) {
		t.Fatalf("满级加成或消耗错误 %+v", got)
	}
	if Change(p, 1, "") != pb_common.ErrCode_OK || len(BattleBonuses(p).PassiveIDs) > 0 {
		t.Fatal("卸下后被动残留")
	}
}

// TestSoulJadeBranchChoice 验证第二格只能明确重选本玉分支，不消耗材料、触发洗练任务或允许陈旧请求。
func TestSoulJadeBranchChoice(t *testing.T) {
	p := newJadePlayer(t)
	mgr := p.GetSoulJadeMgr()
	item := &souljade.Item{ID: "a", ConfigID: 5001, Level: 5, Affixes: []*souljade.Affix{{Attribute: 202, Permille: 20}, {Attribute: 1201}}}
	mgr.AddItem(item)
	mgr.AddItem(&souljade.Item{ID: "m", ConfigID: 5001, Level: 1, Affixes: []*souljade.Affix{{Attribute: 202, Permille: 12}}})
	before := mgr.DeepCopy()
	for _, bad := range []struct {
		material                string
		attribute, branch, pool int32
	}{
		{"m", 1201, 0, 0}, {"m", 1201, 1202, 0}, {"", 1201, 1202, 2},
		{"", 202, 1202, 0}, {"", 1201, 1006, 0}, {"", 1201, 1101, 0}, {"", 1201, 2103, 0},
		{"m", 1101, 0, 0}, {"m", 202, 0, 2}, {"m", 202, 0, 3}, {"m", 202, 0, -1}, {"m", 202, 0, 4},
	} {
		if code := RefineWithOptions(p, "a", bad.material, bad.attribute, RefineOptions{BranchID: bad.branch, Pool: bad.pool}); code == pb_common.ErrCode_OK {
			t.Fatalf("接受了非法请求 %+v", bad)
		}
	}
	if !reflect.DeepEqual(mgr, before) || p.Revision() != 0 {
		t.Fatal("拒绝时不应改变存档")
	}
	if RefineWithOptions(p, "a", "", 1201, RefineOptions{BranchID: 1202}) != pb_common.ErrCode_OK ||
		RefineWithOptions(p, "a", "", 1201, RefineOptions{BranchID: 1201}) == pb_common.ErrCode_OK ||
		RefineWithOptions(p, "a", "", 1202, RefineOptions{BranchID: 1202}) != pb_common.ErrCode_OK ||
		p.Revision() != 1 || item.GetAffixes()[1].GetAttribute() != 1202 || mgr.Item("m") == nil || p.GetTaskCenter() != nil {
		t.Fatalf("切换或重复请求错误 %+v", item)
	}
	if code := Refine(p, "a", "m", 202); code != pb_common.ErrCode_OK || item.GetAffixes()[0].GetPermille() <= 0 {
		t.Fatalf("首格默认洗练应只出属性 %v", code)
	}
}

// TestSoulJadeLegacyEffects 验证旧核心跨槽去重、分支选择优先且升级不改写旧特效。
func TestSoulJadeLegacyEffects(t *testing.T) {
	p := newJadePlayer(t)
	mgr := p.GetSoulJadeMgr()
	item := &souljade.Item{ID: "old", ConfigID: 5001, Level: 15, Affixes: []*souljade.Affix{
		{Attribute: 1001}, {Attribute: 1002}, {Attribute: 1005}, {Attribute: 1006},
	}}
	mgr.AddItem(item)
	mgr.SetSlot(1, "old")
	before := item.DeepCopy()
	if Upgrade(p, "old") != pb_common.ErrCode_OK || !reflect.DeepEqual(before.GetAffixes(), item.GetAffixes()) ||
		!slices.Equal(BattleBonuses(p).PassiveIDs, []int32{1101, 1001, 1002, 1005}) {
		t.Fatal("旧核心或旧分支被覆盖")
	}
	ice := &souljade.Item{ID: "ice", ConfigID: 5007, Level: 4, Affixes: []*souljade.Affix{{Attribute: 1006}}}
	mgr.AddItem(ice)
	mgr.SetSlot(2, "ice")
	if Upgrade(p, "ice") != pb_common.ErrCode_OK || ice.GetAffixes()[0].GetAttribute() != 402 ||
		ice.GetAffixes()[1].GetAttribute() != 1006 || !slices.Equal(BattleBonuses(p).PassiveIDs, []int32{1101, 1001, 1002, 1006}) {
		t.Fatalf("原有分支应保留并优先激活 %+v", BattleBonuses(p))
	}
	if RefineWithOptions(p, "old", "", 1002, RefineOptions{BranchID: 1202}) != pb_common.ErrCode_OK ||
		!slices.Equal(BattleBonuses(p).PassiveIDs, []int32{1101, 1001, 1202, 1006}) {
		t.Fatalf("明确替换后仍有旧词条 %+v", BattleBonuses(p))
	}
}

// TestSoulJadeLegacyCommonLimit 验证旧首格通用词条计入两条上限，跨玉同名效果不重复，属性仍叠加。
func TestSoulJadeLegacyCommonLimit(t *testing.T) {
	p := newJadePlayer(t)
	mgr := p.GetSoulJadeMgr()
	mgr.AddItem(&souljade.Item{ID: "a", ConfigID: 5001, Level: 15, Affixes: []*souljade.Affix{
		{Attribute: 1003}, {Attribute: 1201}, {Attribute: 2103}, {Attribute: 202, Permille: 40},
	}})
	mgr.AddItem(&souljade.Item{ID: "b", ConfigID: 5007, Level: 10, Affixes: []*souljade.Affix{
		{Attribute: 202, Permille: 30}, {Attribute: 1005}, {Attribute: 1003},
	}})
	mgr.AddItem(&souljade.Item{ID: "m", ConfigID: 5007, Level: 1, Affixes: []*souljade.Affix{{Attribute: 402, Permille: 12}}})
	mgr.SetSlot(1, "a")
	mgr.SetSlot(2, "b")
	if got := BattleBonuses(p); got.Buffs[202] != 70 || !slices.Equal(got.PassiveIDs, []int32{1101, 1003, 1201, 2103, 1001, 1005}) {
		t.Fatalf("属性或通用词条重复计算 %+v", got)
	}
	if code := RefineWithOptions(p, "a", "m", 202, RefineOptions{Pool: refineTeam}); code != pb_common.ErrCode_INVALID_ITEM_STATE || mgr.Item("m") == nil {
		t.Fatalf("不应向第四格添加第三条特效 %v", code)
	}
	if code := RefineWithOptions(p, "a", "m", 202, RefineOptions{Pool: refineAttribute}); code != pb_common.ErrCode_OK || mgr.Item("m") != nil {
		t.Fatalf("应保留第四格洗练属性的能力 %v", code)
	}
}
