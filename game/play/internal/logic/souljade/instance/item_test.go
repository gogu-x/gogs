package instance

import (
	"testing"

	"github.com/gogu-x/gogs/game/play/internal/player/souljade"
	"github.com/gogu-x/gogs/glconf"
	"github.com/google/uuid"
)

// TestNewItem 验证初始等级、主词条、实例独立性，以及无效配置拒绝发放。
func TestNewItem(t *testing.T) {
	buffs := glconf.GetAllBuffCfg()
	jades := glconf.GetAllSoulJadeCfg()
	levels := glconf.GetAllSoulJadeLevelCfg()
	t.Cleanup(func() {
		_ = glconf.SetBuffCfgForTest(buffs)
		_ = glconf.SetSoulJadeCfgForTest(jades)
		_ = glconf.SetSoulJadeLevelCfgForTest(levels)
	})
	if err := glconf.SetBuffCfgForTest([]*glconf.BuffCfg{
		{CfgID: 202, Attr: 2, ValueType: glconf.BuffValuePermille},
	}); err != nil {
		t.Fatal(err)
	}
	if err := glconf.SetSoulJadeCfgForTest([]*glconf.SoulJadeCfg{
		{CfgID: 5001, InitialAttribute: 202, InitialPermille: 12},
		{CfgID: 5002, InitialAttribute: 302, InitialPermille: 12},
		{CfgID: 5003, InitialAttribute: 202, InitialPermille: 19},
		{CfgID: 5004, InitialAttribute: 202, InitialPermille: 0},
	}); err != nil {
		t.Fatal(err)
	}
	if err := glconf.SetSoulJadeLevelCfgForTest([]*glconf.SoulJadeLevelCfg{
		{CfgID: 3, AffixCount: 1, NewAffixPermille: 14, RefineMinPermille: 10, RefineMaxPermille: 20, AllowedAttributes: []int32{202}},
		{CfgID: 1, AffixCount: 1, NewAffixPermille: 10, RefineMinPermille: 10, RefineMaxPermille: 18, AllowedAttributes: []int32{202}},
	}); err != nil {
		t.Fatal(err)
	}
	mgr := souljade.NewEmpty()
	a, b := NewItem(5001), NewItem(5001)
	for _, item := range []*souljade.Item{a, b} {
		if !ValidItem(item) || item.GetLevel() != 1 || item.GetConfigID() != 5001 ||
			item.GetAffixes()[0].GetAttribute() != 202 || item.GetAffixes()[0].GetPermille() != 12 {
			t.Fatalf("初始魂玉数据错误 %v", item)
		}
		if uuid.Validate(item.GetID()) != nil || !mgr.AddItem(item) || souljade.IsEquipped(mgr, item.GetID()) {
			t.Fatalf("实例编号或镶嵌状态错误 %v", item)
		}
	}
	a.GetAffixes()[0].SetPermille(14)
	if b.GetAffixes()[0].GetPermille() != 12 {
		t.Fatal("不同魂玉共享了主词条")
	}
	for _, id := range []int32{0, 5002, 5003, 5004, 9999} {
		if NewItem(id) != nil {
			t.Fatalf("无效配置生成了魂玉 %d", id)
		}
	}
	if err := glconf.SetSoulJadeLevelCfgForTest(nil); err != nil {
		t.Fatal(err)
	}
	if NewItem(5001) != nil {
		t.Fatal("缺失等级配置时生成了魂玉")
	}
}
