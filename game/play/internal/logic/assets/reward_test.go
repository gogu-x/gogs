package assets

import (
	"testing"

	"github.com/gogu-x/gogs/game/play/internal/player"
	"github.com/gogu-x/gogs/game/play/internal/player/asset"
	"github.com/gogu-x/gogs/game/play/internal/player/equipment"
	"github.com/gogu-x/gogs/game/play/internal/player/souljade"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
)

// TestInstanceConflict 验证批量预检和单件入包使用同一套编号检查，冲突时不扣费也不覆盖实例。
func TestInstanceConflict(t *testing.T) {
	p := &player.Player{AssetMgr: asset.New(map[uint64]int64{2001: 10}), EquipmentMgr: equipment.New(), SoulJadeMgr: souljade.NewEmpty()}
	equip := &equipment.Item{ID: "equip", ConfigID: 4001, Level: 5}
	jade := &souljade.Item{ID: "jade", ConfigID: 5001, Level: 2}
	p.GetEquipmentMgr().AddItem(equip)
	p.GetSoulJadeMgr().AddItem(jade)
	for _, batch := range []rewardBatch{
		{equips: map[string]*equipment.Item{"equip": {ID: "equip", ConfigID: 4001}}},
		{jades: map[string]*souljade.Item{"jade": {ID: "jade", ConfigID: 5001}}},
	} {
		if code := batch.apply(p, map[uint64]int64{2001: 3}); code != pb_common.ErrCode_INVALID_ITEM_STATE {
			t.Fatalf("未拒绝重复编号 %v", code)
		}
	}
	got, _ := p.GetEquipmentMgr().Get("equip")
	if got != equip || p.GetSoulJadeMgr().Item("jade") != jade || p.GetAssetMgr().Get(2001) != 10 ||
		p.IsDirty() || p.GetAssetMgr().PackChanges() != nil {
		t.Fatal("实例编号冲突后玩家数据发生变化")
	}
}
