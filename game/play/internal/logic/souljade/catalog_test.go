package souljade

import (
	"slices"
	"testing"

	"github.com/gogu-x/gogs/game/play/internal/logic/assets"
	"github.com/gogu-x/gogs/game/play/internal/player"
	"github.com/gogu-x/gogs/game/play/internal/player/asset"
	"github.com/gogu-x/gogs/game/play/internal/player/souljade"
	"github.com/gogu-x/gogs/glconf"
	"github.com/gogu-x/gogs/internal/configtest"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
)

// TestSoulJadeSourceCatalog 逐颗验证正式表的发放、镶嵌、被动升级及满级随机洗练。
func TestSoulJadeSourceCatalog(t *testing.T) {
	const dir = "../../../../../../glconf"
	jades := configtest.Rows[glconf.SoulJadeCfg](t, dir)
	if len(jades) != 80 {
		t.Fatalf("正式表应有 80 种魂玉，实际 %d", len(jades))
	}
	preserveJadeCatalog(t)
	for _, err := range []error{
		glconf.SetBuffCfgForTest(configtest.Rows[glconf.BuffCfg](t, dir)),
		glconf.SetLoadoutInitCfgForTest(configtest.Rows[glconf.LoadoutInitCfg](t, dir)),
		glconf.SetItemCfgForTest(configtest.Rows[glconf.ItemCfg](t, dir)),
		glconf.SetSoulJadeCfgForTest(jades),
		glconf.SetBattlePassiveCfgForTest(configtest.Rows[glconf.BattlePassiveCfg](t, dir)),
		glconf.SetSoulJadeLevelCfgForTest(configtest.Rows[glconf.SoulJadeLevelCfg](t, dir)),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	if glconf.GetSoulJadeInit().GetSoulJadeSlotCount() != 6 {
		t.Fatal("魂玉槽位必须为六个")
	}
	wantPool := []int32{202, 302, 402, 502, 602, 702, 802, 902}
	owners := make(map[int32]int32)
	for _, cfg := range jades {
		id := cfg.GetCfgID()
		passive := cfg.GetInnateEffectID()
		if passive == 0 || owners[passive] != 0 {
			t.Fatalf("魂玉 %d 固定被动错误或与魂玉 %d 重复 %d", id, owners[passive], passive)
		}
		owners[passive] = id
		p := &player.Player{UID: 1, SoulJadeMgr: souljade.NewEmpty(), AssetMgr: asset.New(map[uint64]int64{2001: 100000})}
		if code := assets.AddItem(p, id, 2); code != pb_common.ErrCode_OK {
			t.Fatalf("发放 %d 失败 %v", id, code)
		}
		ids := p.GetSoulJadeMgr().SortedItemIDs()
		item, material := ids[0], ids[1]
		if Change(p, 1, item) != pb_common.ErrCode_OK {
			t.Fatalf("镶嵌 %d 失败", id)
		}
		value := cfg.GetInitialPermille()
		for level := int32(1); level <= 20; level++ {
			if level > 1 {
				if code := Upgrade(p, item); code != pb_common.ErrCode_OK {
					t.Fatalf("%d 升至 %d 失败 %v", id, level, code)
				}
			}
			view := BuildData(p).GetItems()[0]
			got := BattleBonuses(p)
			if view.GetLevel() != level || len(view.GetAffixes()) != 1 || view.GetAffixes()[0].GetAttribute() != cfg.GetInitialAttribute() ||
				view.GetAffixes()[0].GetPermille() != value || got.Buffs[cfg.GetInitialAttribute()] != int64(value) ||
				!slices.Equal(got.PassiveIDs, []int32{passive}) || len(got.PassiveLevels) != 1 || got.PassiveLevels[passive] != level {
				t.Fatalf("魂玉 %d 升至 %d 级后属性或被动错误 %v %+v", id, level, view, got)
			}
			pool := slices.Clone(view.GetRefineAttributes())
			slices.Sort(pool)
			if !slices.Equal(pool, wantPool) {
				t.Fatalf("魂玉 %d 等级 %d 可洗词条范围不符 %v", id, level, pool)
			}
		}
		if code := Refine(p, item, material, 0); code != pb_common.ErrCode_OK {
			t.Fatalf("魂玉 %d 满级后随机洗练失败 %v", id, code)
		}
		updated := p.GetSoulJadeMgr().Item(item)
		if !validItem(updated) || len(updated.GetAffixes()) > 2 || updated.GetPendingAffix() != nil || p.GetSoulJadeMgr().Item(material) != nil {
			t.Fatalf("魂玉 %d 洗练结果或消耗错误 %+v", id, updated)
		}
		got := BattleBonuses(p)
		hedao := int64(0)
		for _, affix := range updated.GetAffixes() {
			if !slices.Contains(wantPool, affix.GetAttribute()) {
				t.Fatalf("魂玉 %d 洗出停用词条 %v", id, affix)
			}
			if affix.GetAttribute() == 902 {
				hedao = int64(affix.GetPermille())
			}
		}
		for _, affix := range updated.GetAffixes() {
			if affix.GetAttribute() != 902 && got.Buffs[affix.GetAttribute()] != (int64(affix.GetPermille())*(1000+hedao)+500)/1000 {
				t.Fatalf("魂玉 %d 随机洗练后属性未生效 %+v", id, got)
			}
		}
		if got.Buffs[902] != 0 || !slices.Equal(got.PassiveIDs, []int32{passive}) || got.PassiveLevels[passive] != 20 {
			t.Fatalf("魂玉 %d 随机洗练后开战加成异常 %+v", id, got)
		}
	}
	for _, passive := range glconf.GetAllBattlePassiveCfg() {
		if owners[passive.GetCfgID()] == 0 {
			t.Fatalf("战斗被动 %d 未绑定独立魂玉", passive.GetCfgID())
		}
	}
}
