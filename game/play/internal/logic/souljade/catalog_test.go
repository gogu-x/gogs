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

// TestSoulJadeSourceCatalog 用正式表逐颗发放、镶嵌、升至满级和重选分支，验证可洗范围与开战被动。
func TestSoulJadeSourceCatalog(t *testing.T) {
	const dir = "../../../../../../glconf"
	jades := configtest.Rows[glconf.SoulJadeCfg](t, dir)
	if len(jades) != 20 {
		t.Fatalf("正式表应有 20 种魂玉，实际 %d", len(jades))
	}
	preserveJadeCatalog(t)
	for _, err := range []error{
		glconf.SetBuffCfgForTest(configtest.Rows[glconf.BuffCfg](t, dir)),
		glconf.SetLoadoutInitCfgForTest(configtest.Rows[glconf.LoadoutInitCfg](t, dir)),
		glconf.SetItemCfgForTest(configtest.Rows[glconf.ItemCfg](t, dir)),
		glconf.SetSoulJadeCfgForTest(jades),
		glconf.SetBattlePassiveCfgForTest(configtest.Rows[glconf.BattlePassiveCfg](t, dir)),
		glconf.SetSoulJadeEffectAffixCfgForTest(configtest.Rows[glconf.SoulJadeEffectAffixCfg](t, dir)),
		glconf.SetSoulJadeLevelCfgForTest(configtest.Rows[glconf.SoulJadeLevelCfg](t, dir)),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	if glconf.GetSoulJadeInit().GetSoulJadeSlotCount() != 6 {
		t.Fatal("魂玉槽位必须为六个")
	}
	for _, cfg := range jades {
		id := cfg.GetCfgID()
		p := &player.Player{UID: 1, SoulJadeMgr: souljade.NewEmpty(), AssetMgr: asset.New(map[uint64]int64{2001: 100000})}
		if code := assets.AddItem(p, id, 1); code != pb_common.ErrCode_OK {
			t.Fatalf("发放 %d 失败 %v", id, code)
		}
		item := p.GetSoulJadeMgr().SortedItemIDs()[0]
		if Change(p, 1, item) != pb_common.ErrCode_OK {
			t.Fatalf("镶嵌 %d 失败", id)
		}
		for level := 1; level <= 20; level++ {
			if level > 1 && Upgrade(p, item) != pb_common.ErrCode_OK {
				t.Fatalf("%d 升至 %d 失败", id, level)
			}
			view := BuildData(p).GetItems()[0]
			want := []int32{cfg.GetInnateEffectID()}
			if level >= 5 {
				want = append(want, cfg.GetBranchA())
			}
			if !slices.Equal(BattleBonuses(p).PassiveIDs, want) || len(view.GetAffixes()) != min(4, 1+level/5) {
				t.Fatalf("魂玉 %d 等级 %d 的专属、分支或养成位不符", id, level)
			}
			total := 4
			if level >= 10 {
				total += 20
			}
			if len(view.GetRefineAttributes()) != total {
				t.Fatalf("魂玉 %d 等级 %d 可洗词条异常 %v", id, level, view.GetRefineAttributes())
			}
			for _, key := range view.GetRefineAttributes() {
				if glconf.GetValidSoulJadeEffectAffix(key).GetPool() >= glconf.SoulJadePoolBranch {
					t.Fatalf("专属或分支混入洗练池 %d", key)
				}
			}
		}
		code := RefineWithOptions(p, item, "", cfg.GetBranchA(), RefineOptions{BranchID: cfg.GetBranchB()})
		if code != pb_common.ErrCode_OK || !slices.Equal(BattleBonuses(p).PassiveIDs, []int32{cfg.GetInnateEffectID(), cfg.GetBranchB()}) {
			t.Fatalf("魂玉 %d 切换分支后开战被动异常", id)
		}
	}
}
