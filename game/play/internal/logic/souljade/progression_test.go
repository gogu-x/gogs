package souljade

import (
	"bytes"
	"reflect"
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
	oldSkills := glconf.GetAllBattleSkillCfg()
	t.Cleanup(func() {
		_ = glconf.SetBuffCfgForTest(oldBuffs)
		_ = glconf.SetLoadoutInitCfgForTest(oldInit)
		_ = glconf.SetItemCfgForTest(oldItems)
		_ = glconf.SetSoulJadeCfgForTest(oldJades)
		_ = glconf.SetBattleSkillCfgForTest(oldSkills)
		_ = glconf.SetSoulJadeLevelCfgForTest(oldLevels)
	})
}

// jadeBand 返回测试技能在指定等级使用的档位编号，与正式表规则一致：一级为技能本身，其余为编号 × 100 + 等级。
func jadeBand(id, level int32) int32 {
	if level == 1 {
		return id
	}
	return id*100 + level
}

// jadeSkillRows 为每个技能生成 20 个等级档位的技能行，档位共用同一技能编号。
func jadeSkillRows(skills ...glconf.BattleSkillCfg) []*glconf.BattleSkillCfg {
	var rows []*glconf.BattleSkillCfg
	for _, skill := range skills {
		for level := int32(1); level <= 20; level++ {
			row := skill
			row.CfgID, row.SkillID = jadeBand(skill.CfgID, level), skill.CfgID
			rows = append(rows, &row)
		}
	}
	return rows
}

// jadeLevelIDs 返回技能 1 至 20 级的档位编号列表，供魂玉表 level_skill_ids 使用。
func jadeLevelIDs(id int32) []int32 {
	ids := make([]int32, 20)
	for i := range ids {
		ids[i] = jadeBand(id, int32(i+1))
	}
	return ids
}

// matchSkills 按槽位顺序比对每项技能的技能编号和等级，并确认下发的是该等级对应的档位。
func matchSkills(skills []*pb_battle.RoleSkill, want ...[2]int32) bool {
	if len(skills) != len(want) {
		return false
	}
	for i, skill := range skills {
		if glconf.GetBattleSkillIDOf(skill.GetSkillConfigId()) != want[i][0] || skill.GetLevel() != want[i][1] {
			return false
		}
	}
	return true
}

// newJadePlayer 安装两颗有固定被动的魂玉、八种可洗数值，测试不依赖外部配置库。
func newJadePlayer(t *testing.T) *player.Player {
	t.Helper()
	preserveJadeCatalog(t)
	var buffs []*glconf.BuffCfg
	for i := int32(1); i <= 9; i++ {
		buffs = append(buffs, &glconf.BuffCfg{CfgID: i*100 + 2, Attr: i, ValueType: glconf.BuffValuePermille})
	}
	var levels []*glconf.SoulJadeLevelCfg
	for i := int32(1); i <= 20; i++ {
		levels = append(levels, &glconf.SoulJadeLevelCfg{
			CfgID: i, UpgradeCost: 1, AffixCount: min(4, 1+i/5), UpgradePermille: 2,
			NewAffixPermille: 10 + 2*i, RefineMinPermille: 8 + 2*i, RefineMaxPermille: 16 + 2*i,
			AllowedAttributes: []int32{202, 302, 402, 502, 602, 702, 802, 902},
		})
	}
	for _, err := range []error{
		glconf.SetBuffCfgForTest(buffs),
		glconf.SetLoadoutInitCfgForTest([]*glconf.LoadoutInitCfg{{CfgID: 1, EssenceItemID: 2001, SoulJadeSlotCount: 6}}),
		glconf.SetItemCfgForTest([]*glconf.ItemCfg{{CfgID: 5001, Type: asset.ItemTypeSoulJade}, {CfgID: 5007, Type: asset.ItemTypeSoulJade}}),
		glconf.SetSoulJadeCfgForTest([]*glconf.SoulJadeCfg{
			{CfgID: 5001, InitialAttribute: 202, InitialPermille: 12, InnateEffectID: 1101, LevelSkillIDs: jadeLevelIDs(1101)},
			{CfgID: 5007, InitialAttribute: 402, InitialPermille: 12, InnateEffectID: 1001, LevelSkillIDs: jadeLevelIDs(1001)},
		}),
		glconf.SetBattleSkillCfgForTest(jadeSkillRows(
			glconf.BattleSkillCfg{CfgID: 1001, SkillType: glconf.SkillPassive},
			glconf.BattleSkillCfg{CfgID: 1101, SkillType: glconf.SkillPassive},
		)),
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
	if skills := BattleBonuses(p).Skills; !matchSkills(skills, [2]int32{1001, 1}, [2]int32{1101, 2}) {
		t.Fatalf("不同魂玉的被动等级错误 %v", skills)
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
	if skills := BattleBonuses(p).Skills; !matchSkills(skills, [2]int32{1001, 1}, [2]int32{1101, 1}) {
		t.Fatalf("同款魂玉替换后未使用新实例的等级 %v", skills)
	}
}

// TestSoulJadeUpgradeRejectsInvalidCount 验证空词条或超出当前等级上限时升级失败且不扣玉髓。
func TestSoulJadeUpgradeRejectsInvalidCount(t *testing.T) {
	p := newJadePlayer(t)
	item := &souljade.Item{ID: "a", ConfigID: 5001, Level: 4}
	p.GetSoulJadeMgr().AddItem(item)
	for _, affixes := range [][]*souljade.Affix{nil, {{Attribute: 202, Permille: 18}, {Attribute: 302, Permille: 18}}} {
		item.SetAffixes(affixes)
		before := item.DeepCopy()
		if Upgrade(p, "a") != pb_common.ErrCode_INVALID_ITEM_STATE || !reflect.DeepEqual(item, before) ||
			p.GetAssetMgr().Get(2001) != 19 || p.Revision() != 0 {
			t.Fatalf("未拦截词条数量异常的魂玉 %+v", item)
		}
	}
}

// TestSoulJadeProgression 验证被动随魂玉升级，已有和洗练追加的词条不变。
func TestSoulJadeProgression(t *testing.T) {
	p := newJadePlayer(t)
	if code := assets.AddItem(p, 5001, 1); code != pb_common.ErrCode_OK {
		t.Fatal(code)
	}
	mgr := p.GetSoulJadeMgr()
	ids := mgr.SortedItemIDs()
	item := mgr.Item(ids[0])
	if len(BattleBonuses(p).Skills) > 0 || Change(p, 1, ids[0]) != pb_common.ErrCode_OK {
		t.Fatal("未镶嵌就激活专属或镶嵌失败")
	}
	if got := BattleBonuses(p); !matchSkills(got.Skills, [2]int32{1101, 1}) || got.Buffs[202] != 12 {
		t.Fatalf("一级加成错误 %+v", got)
	}
	for level := int32(2); level <= 20; level++ {
		before := item.DeepCopy()
		if Upgrade(p, ids[0]) != pb_common.ErrCode_OK {
			t.Fatalf("升至 %d 级失败", level)
		}
		view := BuildData(p).GetItems()[0]
		if len(view.GetAffixes()) != len(before.GetAffixes()) || view.GetLevel() != level ||
			!matchSkills(BattleBonuses(p).Skills, [2]int32{1101, level}) || !reflect.DeepEqual(item.GetAffixes(), before.GetAffixes()) {
			t.Fatalf("升级后等级或词条数量错误 %v", view)
		}
		for i, old := range before.GetAffixes() {
			if affix := view.GetAffixes()[i]; affix.GetAttribute() != old.GetAttribute() || affix.GetPermille() != old.GetPermille() {
				t.Fatalf("升级后词条或数值错误 %v", view)
			}
		}
		// 模拟洗练已追加属性、吸血和首领增伤，逐级检查下一次升级。
		switch level {
		case 5:
			item.AddAffix(&souljade.Affix{Attribute: 302, Permille: 25})
		case 10:
			item.AddAffix(&souljade.Affix{Attribute: 502, Permille: 30})
		case 15:
			item.AddAffix(&souljade.Affix{Attribute: 602, Permille: 40})
		}
	}
	got := BattleBonuses(p.DeepCopy())
	if len(mgr.GetItems()) != 1 || p.GetAssetMgr().Get(2001) != 0 || got.Buffs[202] != 12 ||
		got.Buffs[302] != 25 || got.Buffs[502] != 30 || got.Buffs[602] != 40 || !matchSkills(got.Skills, [2]int32{1101, 20}) {
		t.Fatalf("满级加成或消耗错误 %+v", got)
	}
	if Change(p, 1, "") != pb_common.ErrCode_OK || len(BattleBonuses(p).Skills) > 0 {
		t.Fatal("卸下后被动残留")
	}
}

// TestSoulJadeUpgradePreservesEveryAttribute 验证八种数值和合道结算均不随被动升级变化。
func TestSoulJadeUpgradePreservesEveryAttribute(t *testing.T) {
	p := newJadePlayer(t)
	mgr := p.GetSoulJadeMgr()
	mgr.AddItem(&souljade.Item{ID: "a", ConfigID: 5001, Level: 19, Affixes: []*souljade.Affix{
		{Attribute: 202, Permille: 46}, {Attribute: 302, Permille: 50},
		{Attribute: 402, Permille: 54}, {Attribute: 502, Permille: 49},
	}})
	mgr.AddItem(&souljade.Item{ID: "b", ConfigID: 5007, Level: 19, Affixes: []*souljade.Affix{
		{Attribute: 602, Permille: 54}, {Attribute: 702, Permille: 51},
		{Attribute: 802, Permille: 52}, {Attribute: 902, Permille: 540},
	}})
	mgr.SetSlot(1, "a")
	mgr.SetSlot(2, "b")
	before, bonuses := mgr.DeepCopy(), BattleBonuses(p)
	for _, id := range []string{"a", "b"} {
		if code := Upgrade(p, id); code != pb_common.ErrCode_OK || mgr.Item(id).GetLevel() != 20 ||
			!reflect.DeepEqual(mgr.Item(id).GetAffixes(), before.Item(id).GetAffixes()) {
			t.Fatalf("升级到满级时不应修改任何词条 %v %v", code, mgr.Item(id))
		}
	}
	after := BattleBonuses(p)
	if !reflect.DeepEqual(bonuses.Buffs, after.Buffs) || len(after.Buffs) != 7 ||
		!matchSkills(bonuses.Skills, [2]int32{1101, 19}, [2]int32{1001, 19}) ||
		!matchSkills(after.Skills, [2]int32{1101, 20}, [2]int32{1001, 20}) {
		t.Fatalf("升级前后被动等级或词条汇总错误 %+v %+v", bonuses, after)
	}
}

// TestSoulJadeRejectsDirectedRefinement 验证指定词条、指定池、旧版免费切换和预览均被拒绝且不扣材料。
func TestSoulJadeRejectsDirectedRefinement(t *testing.T) {
	p := newJadePlayer(t)
	mgr := p.GetSoulJadeMgr()
	item := &souljade.Item{ID: "a", ConfigID: 5001, Level: 5, Affixes: []*souljade.Affix{{Attribute: 202, Permille: 20}, {Attribute: 502, Permille: 20}}}
	mgr.AddItem(item)
	mgr.AddItem(&souljade.Item{ID: "m", ConfigID: 5001, Level: 1, Affixes: []*souljade.Affix{{Attribute: 202, Permille: 12}}})
	before := mgr.DeepCopy()
	for _, bad := range []struct {
		material                        string
		attribute, branch, pool, action int32
	}{
		{"", 1201, 1202, 0, 0}, {"m", 0, 1202, 0, 0},
		{"m", 202, 0, 0, 0}, {"m", 1201, 0, 0, 0}, {"m", -1, 0, 0, 0},
		{"m", 0, 0, 1, 0}, {"m", 0, 0, 2, 0}, {"m", 0, 0, 3, 0}, {"m", 0, 0, 4, 0},
		{"m", 0, 0, 0, 1}, {"m", 0, 0, 0, 2}, {"m", 0, 0, 0, 3}, {"m", 202, 0, 0, 1}, {"m", 1201, 0, 3, 1},
	} {
		opts := RefineOptions{BranchID: bad.branch, Pool: bad.pool, Action: bad.action}
		if code := RefineWithOptions(p, "a", bad.material, bad.attribute, opts); code == pb_common.ErrCode_OK {
			t.Fatalf("接受了非法请求 %+v", bad)
		}
	}
	if !reflect.DeepEqual(mgr, before) || p.Revision() != 0 {
		t.Fatal("拒绝时不应改变存档")
	}
}

// TestSoulJadeRandomReset 用固定随机源验证词条满额时，每个位置均可被重置。
func TestSoulJadeRandomReset(t *testing.T) {
	newJadePlayer(t)
	item := &souljade.Item{ID: "a", ConfigID: 5001, Level: 5, Affixes: []*souljade.Affix{{Attribute: 202, Permille: 20}, {Attribute: 502, Permille: 20}}}
	for i, wantID := range []int32{202, 302} {
		// 依次抽取被重置的位置、首个属性候选和最低数值。
		affixes, code := rollRefinement(item, bytes.NewReader([]byte{byte(i), 0, 0}))
		if code != pb_common.ErrCode_OK || len(affixes) != 2 || affixes[i].GetAttribute() != wantID || affixes[i].GetPermille() != 18 ||
			!reflect.DeepEqual(affixes[1-i], item.GetAffixes()[1-i]) {
			t.Fatalf("随机重置第 %d 格错误 %v %+v", i+1, code, affixes)
		}
	}
}

// TestSoulJadeRejectsInvalidAffixes 验证生命、特效和零值词条不参与展示、养成或战斗。
func TestSoulJadeRejectsInvalidAffixes(t *testing.T) {
	p := newJadePlayer(t)
	mgr := p.GetSoulJadeMgr()
	item := &souljade.Item{ID: "a", ConfigID: 5001, Level: 5}
	mgr.AddItem(item)
	mgr.AddItem(&souljade.Item{ID: "m", ConfigID: 5007, Level: 1, Affixes: []*souljade.Affix{{Attribute: 402, Permille: 12}}})
	mgr.SetSlot(1, "a")
	for _, bad := range []*souljade.Affix{{Attribute: 102, Permille: 20}, {Attribute: 1001}, {Attribute: 2103}, {Attribute: 402}} {
		item.SetAffixes([]*souljade.Affix{{Attribute: 202, Permille: 20}, bad})
		before := mgr.DeepCopy()
		got := BattleBonuses(p)
		if validItem(item) || len(BuildData(p).GetItems()) != 1 || len(got.Skills) != 0 || len(got.Buffs) != 0 ||
			Upgrade(p, "a") != pb_common.ErrCode_INVALID_ITEM_STATE || Refine(p, "a", "m", 0) != pb_common.ErrCode_INVALID_ITEM_STATE ||
			!reflect.DeepEqual(mgr, before) || p.Revision() != 0 {
			t.Fatalf("非法词条被接受或存档被改写 %v", bad)
		}
	}
}

// TestSoulJadeHedao 验证本玉四舍五入、跨玉隔离、原始词条与固定被动不被放大。
func TestSoulJadeHedao(t *testing.T) {
	p := newJadePlayer(t)
	mgr := p.GetSoulJadeMgr()
	a := &souljade.Item{ID: "a", ConfigID: 5001, Level: 15, Affixes: []*souljade.Affix{
		{Attribute: 202, Permille: 41}, {Attribute: 702, Permille: 42},
		{Attribute: 902, Permille: 250}, {Attribute: 802, Permille: 43},
	}}
	b := &souljade.Item{ID: "b", ConfigID: 5007, Level: 10, Affixes: []*souljade.Affix{
		{Attribute: 202, Permille: 30}, {Attribute: 602, Permille: 33},
	}}
	mgr.AddItem(a)
	mgr.AddItem(b)
	mgr.SetSlot(1, "a")
	mgr.SetSlot(2, "b")
	before := mgr.DeepCopy()
	if got := BattleBonuses(p); !reflect.DeepEqual(got.Buffs, map[int32]int64{202: 81, 702: 53, 802: 54, 602: 33}) ||
		!matchSkills(got.Skills, [2]int32{1101, 15}, [2]int32{1001, 10}) {
		t.Fatalf("合道结算错误 %+v", got)
	}
	view := BuildData(p)
	if len(view.GetBuffs()) != 4 || view.GetItems()[0].GetAffixes()[2].GetPermille() != 250 || !reflect.DeepEqual(before, mgr) {
		t.Fatalf("汇总时不应放大合道本身、覆盖原始数值或保存结算结果 %v", view)
	}
	a.SetAffixes([]*souljade.Affix{{Attribute: 902, Permille: 460}})
	if got := BattleBonuses(p); !reflect.DeepEqual(got.Buffs, map[int32]int64{202: 30, 602: 33}) ||
		!matchSkills(got.Skills, [2]int32{1101, 15}, [2]int32{1001, 10}) {
		t.Fatalf("仅有合道时不应加成本玉被动或其他玉 %+v", got)
	}
	if Upgrade(p, "a") != pb_common.ErrCode_OK || a.GetAffixes()[0].GetPermille() != 460 || len(a.GetAffixes()) != 1 {
		t.Fatal("升级不应增加合道的数值或生成词条")
	}
	a.GetAffixes()[0].SetPermille(481)
	if validItem(a) {
		t.Fatal("合道不应超过普通属性上限的十倍")
	}
}
