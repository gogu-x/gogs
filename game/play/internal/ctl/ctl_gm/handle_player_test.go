package ctl_gm

import (
	"testing"

	"github.com/gogu-x/gogs/game/play/internal/player"
	"github.com/gogu-x/gogs/game/play/internal/player/asset"
	"github.com/gogu-x/gogs/glconf"
	"github.com/gogu-x/gogs/pb/sspb"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// TestAdjustAsset 验证资源调整、存档重载和过期审批。
func TestAdjustAsset(t *testing.T) {
	previous := glconf.GetAllItemCfg()
	t.Cleanup(func() { _ = glconf.SetItemCfgForTest(previous) })
	if err := glconf.SetItemCfgForTest([]*glconf.ItemCfg{{CfgID: 2001, Type: asset.ItemTypeNormal}}); err != nil {
		t.Fatal(err)
	}
	p := &player.Player{UID: 123, AssetMgr: &asset.Mgr{Assets: map[uint64]int64{2001: 10}}}
	cmd := &sspb.GMCommand{Task: "GM-1", UID: 123, Line: "asset.adjust 2001 2 10"}
	if got, after := execute(p, cmd); after == nil || got.Code != "ok" || got.Output != "12" || !p.IsDirty() {
		t.Fatal(got)
	}
	raw, err := bson.Marshal(p.DeepCopy())
	if err != nil {
		t.Fatal(err)
	}
	var saved player.Player
	if err := bson.Unmarshal(raw, &saved); err != nil {
		t.Fatal(err)
	}
	if saved.GetAssetMgr().Get(2001) != 12 {
		t.Fatal("asset not saved")
	}
	cmd.Task = "GM-2"
	if got, _ := execute(&saved, cmd); got.Code != "conflict" {
		t.Fatal(got)
	}
	cmd.Line = "asset.adjust 2001 -15"
	if got, _ := execute(&saved, cmd); got.Code != "invalid_balance" || saved.GetAssetMgr().Get(2001) != 12 {
		t.Fatal(got)
	}
}

// TestGMCommands 验证非资源查询、未知指令和错误参数都不会修改数据。
func TestGMCommands(t *testing.T) {
	p := &player.Player{UID: 123, Level: 7, Name: "test"}
	for line, want := range map[string]string{
		"player.info":       "ok",
		"  player.info  ":   "ok",
		"player.info extra": "invalid",
		"   ":               "invalid",
		"unknown":           "unsupported_command",
		"asset.adjust 1":    "invalid",
		"asset.adjust 1 0":  "invalid",
	} {
		got, after := execute(p, &sspb.GMCommand{Task: "t", UID: 123, Line: line})
		if after != nil || got.GetCode() != want || (line == "player.info" && got.GetOutput() == "") {
			t.Fatal(line, got)
		}
	}
}
