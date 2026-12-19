package ctl_gm

import (
	"testing"
	"time"

	gmlogic "github.com/gogu-x/gogs/game/play/internal/logic/gm"
	"github.com/gogu-x/gogs/game/play/internal/player"
	"github.com/gogu-x/gogs/game/play/internal/player/asset"
	"github.com/gogu-x/gogs/glconf"
	"github.com/gogu-x/gogs/gmt/gm"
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
	raw, err := bson.Marshal(player.NewPersistenceModel(p).Clone(p))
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
	if got, after := execute(&saved, cmd); got.Code != "ok" || got.Output != "12" || after != nil {
		t.Fatalf("旧版指令应按任务编号去重，实际回执 %v", got)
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

// TestPlayerRoutes 验证玩家指令的描述来自本地路由，修改展示副本不影响执行。
func TestPlayerRoutes(t *testing.T) {
	commands := gmlogic.Commands()
	if len(commands) < 4 || commands[0].Name != "player.info" || !commands[0].ReadOnly ||
		commands[1].Name != "asset.adjust" || !commands[1].NeedApprove || len(commands[1].Params) != 3 ||
		commands[2].Name != "item.add" || commands[2].Permission != "item.add" || commands[2].ReadOnly ||
		!commands[2].NeedApprove || len(commands[2].Params) != 2 ||
		commands[3].Name != "item.get" || commands[3].Permission != "item.get" || !commands[3].ReadOnly ||
		commands[3].NeedApprove || len(commands[3].Params) != 1 {
		t.Fatalf("玩家指令描述不完整 %v", commands)
	}
	for _, cmd := range commands {
		if cmd.Mode != gm.PerPlayer || len(cmd.Scopes) != 1 || cmd.Scopes[0] != gm.Player {
			t.Fatalf("玩家指令作用域错误 %v", cmd)
		}
	}
	commands[0].Name = "unknown"
	commands[0].Scopes[0] = gm.Server
	commands[1].Params[0].Type = "string"
	if gmlogic.Commands()[1].Params[0].Type != "int32" {
		t.Fatal("修改展示副本影响了参数类型")
	}
	got, _ := execute(&player.Player{UID: 123}, &sspb.GMCommand{Task: "t", UID: 123, Line: "player.info"})
	if got.Code != "ok" {
		t.Fatalf("修改展示副本影响了玩家指令执行 %v", got)
	}
}

// TestAssetReplay 验证存盘前后重放相同指令均返回原结果，不重复加款、标脏或推送。
func TestAssetReplay(t *testing.T) {
	previous := glconf.GetAllItemCfg()
	t.Cleanup(func() { _ = glconf.SetItemCfgForTest(previous) })
	if err := glconf.SetItemCfgForTest([]*glconf.ItemCfg{{CfgID: 2001, Type: asset.ItemTypeNormal}}); err != nil {
		t.Fatal(err)
	}
	p := &player.Player{UID: 123, AssetMgr: asset.New(map[uint64]int64{2001: 10})}
	cmd := &sspb.GMCommand{
		UID: 123, Scope: "player", Task: "GM-1", Line: "asset.adjust 2001 2 10",
		ExecutionId: gm.ExecutionID("GM-1", gm.PerPlayer, 1, 1, 123),
		ExpiresAt:   time.Now().Add(time.Hour).Unix(),
	}
	if got, after := execute(p, cmd); got.Code != "ok" || got.Output != "12" || after == nil {
		t.Fatal(got)
	}
	if p.GetAssetMgr().PackChanges() == nil {
		t.Fatal("首次执行没有资源变化")
	}
	revision := p.Revision()
	if got, after := execute(p, cmd); got.Code != "ok" || got.Output != "12" || after == nil {
		t.Fatalf("重放时应复用结果并等待存盘，实际回执 %v", got)
	}
	if p.Revision() != revision || p.GetAssetMgr().PackChanges() != nil {
		t.Fatal("重复执行产生了二次写入或资源通知")
	}

	// 后续余额发生变化时，重放回执仍应与首次执行一致。
	p.GetAssetMgr().Add(2001, 5)
	snapshot := player.NewPersistenceModel(p).Clone(p).(*player.Player)
	delete(p.GMReceipts, cmd.ExecutionId)
	raw, err := bson.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	var saved player.Player
	if err := bson.Unmarshal(raw, &saved); err != nil {
		t.Fatal(err)
	}
	cmd.Line = "  asset.adjust  2001 2 10 "
	if got, after := execute(&saved, cmd); got.Code != "ok" || got.Output != "12" || after != nil {
		t.Fatalf("存档重载后应直接返回已保存的结果，实际回执 %v", got)
	}
	cmd.Line = "asset.adjust 2001 4"
	if got, after := execute(&saved, cmd); got.Code != "execution_conflict" || after != nil {
		t.Fatal(got)
	}
	if saved.GetAssetMgr().Get(2001) != 17 || saved.IsDirty() || saved.GetAssetMgr().PackChanges() != nil {
		t.Fatal("存档重载后重放指令改变了玩家数据")
	}
}

// TestGMTargetAndDeadline 验证玩家作用域、归属和排队期间过期的指令。
func TestGMTargetAndDeadline(t *testing.T) {
	p := &player.Player{UID: 123}
	for _, tc := range []struct {
		cmd  *sspb.GMCommand
		code string
	}{
		{&sspb.GMCommand{UID: 123, Task: "t", Scope: "global", Line: "asset.adjust 2001 2"}, "invalid_scope"},
		{&sspb.GMCommand{UID: 123, Task: "t", Scope: "server", Line: "item.add 5001 1"}, "invalid_scope"},
		{&sspb.GMCommand{UID: 123, Task: "t", ReadOnly: true, Line: "item.add 5001 1"}, "forbidden"},
		{&sspb.GMCommand{UID: 123, Task: "t", Line: "server.online"}, "unsupported_command"},
		{&sspb.GMCommand{UID: 123, Task: "t", ReadOnly: true, Line: "asset.adjust 2001 2"}, "forbidden"},
		{&sspb.GMCommand{UID: 124, Task: "t", Line: "player.info"}, "invalid"},
		{&sspb.GMCommand{UID: 123, Task: "t", Line: "asset.adjust 2001 2", ExpiresAt: time.Now().Unix() - 1}, "expired"},
		{&sspb.GMCommand{UID: 123, Task: "t", Line: "asset.adjust 2001 2", ExecutionId: "$invalid.key"}, "invalid"},
	} {
		if got, after := execute(p, tc.cmd); got.Code != tc.code || after != nil || p.IsDirty() || len(p.GMReceipts) != 0 {
			t.Fatalf("非法目标或过期指令处理错误，指令 %v，回执 %v", tc.cmd, got)
		}
	}
}

// TestGMCommands 验证非资源查询、未知指令和错误参数都不会修改数据。
func TestGMCommands(t *testing.T) {
	p := &player.Player{UID: 123, Level: 7, Name: "test"}
	for line, want := range map[string]string{
		"player.info":               "ok",
		"  player.info  ":           "ok",
		"player.info extra":         "invalid",
		"   ":                       "invalid",
		"unknown":                   "unsupported_command",
		"item.get":                  "invalid",
		"item.get 0":                "invalid_item",
		"item.get bad":              "invalid_item",
		"item.get 9999":             "invalid_item",
		"item.get 5001 1":           "invalid",
		"asset.adjust 1":            "invalid",
		"asset.adjust 1 0":          "invalid",
		"asset.adjust 0 10":         "invalid_item",
		"asset.adjust -1 10":        "invalid_item",
		"asset.adjust bad 10":       "invalid_item",
		"asset.adjust 2147483648 1": "invalid_item",
		"asset.adjust 1 100000001":  "invalid",
		"asset.adjust 1 -100000001": "invalid",
		"asset.adjust 1 2 bad":      "invalid",
	} {
		got, after := execute(p, &sspb.GMCommand{Task: "t", UID: 123, Line: line})
		if after != nil || got.GetCode() != want || (line == "player.info" && got.GetOutput() == "") {
			t.Fatal(line, got)
		}
	}
}
