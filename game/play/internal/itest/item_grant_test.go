package itest

import (
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/gogu-x/gogs/game/play/internal/logic"
	"github.com/gogu-x/gogs/game/play/internal/logic/assets"
	"github.com/gogu-x/gogs/game/play/internal/logic/gm"
	"github.com/gogu-x/gogs/game/play/internal/player"
	"github.com/gogu-x/gogs/game/play/internal/player/asset"
	"github.com/gogu-x/gogs/game/play/internal/player/role"
	"github.com/gogu-x/gogs/glconf"
	"github.com/gogu-x/gogs/ipb"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
	"github.com/gogu-x/gogs/pb/cspb/pb_equipment"
	"github.com/gogu-x/gogs/pb/cspb/pb_souljade"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// newGrantPlayer 准备普通资源、装备、魂玉和一条缺失魂玉定义的道具配置。
func newGrantPlayer(t *testing.T) *player.Player {
	t.Helper()
	installEquipmentConfig(t)
	installSoulJadeConfig(t)
	previous := glconf.GetAllItemCfg()
	t.Cleanup(func() { _ = glconf.SetItemCfgForTest(previous) })
	if err := glconf.SetItemCfgForTest([]*glconf.ItemCfg{
		{CfgID: testEssenceID, Type: asset.ItemTypeNormal, Name: "玉髓"},
		{CfgID: 4077, Type: asset.ItemTypeEquipment, Name: "法袍"},
		{CfgID: 4078, Type: asset.ItemTypeEquipment, Name: "另一件法袍"},
		{CfgID: testSoulJadeID, Type: asset.ItemTypeSoulJade, Name: "烈阳·破阵"},
		{CfgID: 5002, Type: asset.ItemTypeSoulJade},
		{CfgID: 6001, Type: 99},
	}); err != nil {
		t.Fatal(err)
	}
	p := logic.NewPlayerData(testUID)
	p.GetRoleMgr().SetCharacter(&role.Role{ID: "test-role", Level: 1})
	p.SetDirty(false)
	return p
}

// TestAssetGetAndAdd 验证普通资源接口只接收数量型道具，不创建装备或魂玉实例。
func TestAssetGetAndAdd(t *testing.T) {
	p := newGrantPlayer(t)
	p.SetAssetMgr(nil)
	for _, id := range []int32{4077, testSoulJadeID, 9999} {
		if _, code := assets.Get(p, id); code == pb_common.ErrCode_OK {
			t.Fatalf("普通资源接口接受了非普通资源编号 %d", id)
		}
		if code := assets.Add(p, id, 1); code == pb_common.ErrCode_OK {
			t.Fatalf("普通资源接口写入了非普通资源编号 %d", id)
		}
	}
	if p.GetAssetMgr() != nil || p.IsDirty() || len(p.GetEquipmentMgr().GetItems()) != 0 || len(p.GetSoulJadeMgr().GetItems()) != 0 {
		t.Fatal("被拒绝的资源操作改变了玩家存档")
	}
	if count, code := assets.Get(p, testEssenceID); code != pb_common.ErrCode_OK || count != 0 || p.GetAssetMgr() != nil {
		t.Fatal("只读查询未持有的普通资源时应返回零")
	}
	if code := assets.Add(p, testEssenceID, 100); code != pb_common.ErrCode_OK || !p.IsDirty() {
		t.Fatalf("普通资源添加失败 %v", code)
	}
	if count, code := assets.Get(p, testEssenceID); code != pb_common.ErrCode_OK || count != 100 {
		t.Fatalf("普通资源余额错误 count=%d code=%v", count, code)
	}
	if code := assets.AddItem(p, testEssenceID, 5); code != pb_common.ErrCode_OK || p.GetAssetMgr().Get(testEssenceID) != 105 {
		t.Fatalf("通用道具入口未使用同一份普通资源余额 %v", code)
	}
}

// TestItemGetAndAdd 验证直接按编号增加及查询，统计持有数量并保留待推送的余额变化。
func TestItemGetAndAdd(t *testing.T) {
	p := newGrantPlayer(t)
	p.SetAssetMgr(nil)
	for _, id := range []int32{testEssenceID, 4077, testSoulJadeID} {
		if count, code := assets.GetItem(p, id); code != pb_common.ErrCode_OK || count != 0 || p.IsDirty() {
			t.Fatalf("初始持有量错误 id=%d count=%d code=%v", id, count, code)
		}
	}
	if p.GetAssetMgr() != nil {
		t.Fatal("只读查询创建了资源模块")
	}
	for _, op := range []struct {
		id    int32
		count int64
	}{{testEssenceID, 100}, {testEssenceID, 5}, {4077, 2}, {4078, 1}, {testSoulJadeID, 3}} {
		revision := p.Revision()
		if code := assets.AddItem(p, op.id, op.count); code != pb_common.ErrCode_OK || p.Revision() != revision+1 || !p.IsDirty() {
			t.Fatalf("增加道具失败 id=%d count=%d code=%v", op.id, op.count, code)
		}
	}
	character, _ := p.GetRoleMgr().GetCharacter()
	for _, item := range p.GetEquipmentMgr().GetItems() {
		if item.GetConfigID() == 4077 {
			character.AddEquipmentID(item.GetID())
			break
		}
	}
	p.GetSoulJadeMgr().SetSlot(1, p.GetSoulJadeMgr().SortedItemIDs()[0])
	p.SetDirty(false)
	revision := p.Revision()
	for id, want := range map[int32]int64{testEssenceID: 105, 4077: 2, 4078: 1, testSoulJadeID: 3} {
		if count, code := assets.GetItem(p, id); code != pb_common.ErrCode_OK || count != want {
			t.Fatalf("持有量错误 id=%d count=%d want=%d code=%v", id, count, want, code)
		}
		line := "item.get " + strconv.Itoa(int(id))
		got := gm.Execute(p, gm.Request{Task: "query", Line: line, ReadOnly: true})
		if got.Code != "ok" || got.Output != strconv.FormatInt(want, 10) || got.WaitForSave || got.AssetsChanged {
			t.Fatalf("只读查询 %q 返回异常 %+v", line, got)
		}
	}
	changes := p.GetAssetMgr().PackChanges().GetAssets()
	if p.IsDirty() || p.Revision() != revision || len(p.GMReceipts) != 0 || len(changes) != 1 ||
		changes[0].GetId() != testEssenceID || changes[0].GetCount() != 105 {
		t.Fatal("查询意外写入了存档或改变了待推送的余额")
	}
}

// TestInvalidAssetAndItem 验证无效参数、配置缺失和余额溢出均不会写入数据。
func TestInvalidAssetAndItem(t *testing.T) {
	p := newGrantPlayer(t)
	p.SetAssetMgr(asset.New(map[uint64]int64{testEssenceID: math.MaxInt64}))
	for _, id := range []int32{-1, 0, 6001, 9999} {
		if _, code := assets.GetItem(p, id); code == pb_common.ErrCode_OK {
			t.Fatalf("未知道具 %d 被当成零余额", id)
		}
		if code := assets.AddItem(p, id, 1); code == pb_common.ErrCode_OK {
			t.Fatalf("增加未知道具 %d 成功", id)
		}
	}
	for _, count := range []int64{-1, 0, 1} {
		if code := assets.Add(p, testEssenceID, count); code != pb_common.ErrCode_PARAM {
			t.Fatalf("非法增加数量 %d 未被拒绝", count)
		}
	}
	if got, code := assets.Get(p, testEssenceID); code != pb_common.ErrCode_OK || got != math.MaxInt64 ||
		p.IsDirty() || p.GetAssetMgr().PackChanges() != nil {
		t.Fatal("失败后玩家资产发生变化")
	}
}

// TestGMItemAdd 验证三种道具的发放、重复执行、存盘重载和客户端查询。
func TestGMItemAdd(t *testing.T) {
	p := newGrantPlayer(t)
	p.SetAssetMgr(nil)
	req := gm.Request{Task: "grant-jade", ExecutionID: "jade-1", Line: "item.add 5001 1"}
	revision := p.Revision()
	granted := gm.Execute(p, req)
	if granted.Code != "ok" || !strings.Contains(granted.Output, "烈阳·破阵") || granted.AssetsChanged ||
		!granted.WaitForSave || p.Revision() != revision+1 || len(p.GetSoulJadeMgr().GetItems()) != 1 {
		t.Fatalf("魂玉发放结果异常 %+v", granted)
	}
	id := p.GetSoulJadeMgr().SortedItemIDs()[0]
	if replay := gm.Execute(p, req); replay != granted || p.Revision() != revision+1 || len(p.GetSoulJadeMgr().GetItems()) != 1 {
		t.Fatalf("存盘前重复发放 %+v", replay)
	}
	equip := gm.Execute(p, gm.Request{Task: "grant-equip", Line: "item.add 4077 2"})
	if equip.Code != "ok" || equip.AssetsChanged || !equip.WaitForSave || p.GetAssetMgr() != nil {
		t.Fatalf("装备发放影响了普通资源 %+v", equip)
	}
	normal := gm.Execute(p, gm.Request{Task: "grant-essence", Line: "item.add 2001 100"})
	changes := p.GetAssetMgr().PackChanges().GetAssets()
	if normal.Code != "ok" || !normal.AssetsChanged || !normal.WaitForSave || len(changes) != 1 ||
		changes[0].GetId() != testEssenceID || changes[0].GetCount() != 100 {
		t.Fatalf("普通资源变化异常 %+v %v", normal, changes)
	}

	raw, err := bson.Marshal(player.NewPersistenceModel(p).Clone(p))
	if err != nil {
		t.Fatal(err)
	}
	var saved player.Player
	if err := bson.Unmarshal(raw, &saved); err != nil {
		t.Fatal(err)
	}
	if replay := gm.Execute(&saved, req); replay.Code != "ok" || replay.Output != granted.Output || replay.WaitForSave || saved.IsDirty() {
		t.Fatalf("重载后重复发放 %+v", replay)
	}
	req.Line = "item.add 5001 2"
	if got := gm.Execute(&saved, req); got.Code != "execution_conflict" || saved.IsDirty() {
		t.Fatalf("执行编号被不同数量复用 %+v", got)
	}
	h := newPlayerHarness(t, &saved)
	jades := h.send(&pb_souljade.GetRoleSoulJadeReq{UID: testUID, RequestId: 1}).(*pb_souljade.GetRoleSoulJadeAck).GetData()
	items := jades.GetItems()
	if len(items) != 1 || items[0].GetInstanceId() != id || items[0].GetConfigId() != testSoulJadeID ||
		items[0].GetLevel() != 1 || len(items[0].GetAffixes()) != 1 || len(jades.GetBuffs()) != 0 {
		t.Fatalf("存档重载后魂玉查询结果错误 %v", jades)
	}
	equips := h.send(&pb_equipment.GetRoleEquipmentReq{UID: testUID, RequestId: 2}).(*pb_equipment.GetRoleEquipmentAck).GetData().GetItems()
	if len(equips) != 2 || equips[0].GetInstanceId() == equips[1].GetInstanceId() || equips[0].GetEquipped() ||
		equips[1].GetEquipped() || equips[0].GetConfigId() != 4077 || equips[0].GetLevel() != 4 {
		t.Fatalf("存档重载后装备查询结果错误 %v", equips)
	}
}

// TestGMItemAddRejected 验证无效命令不修改数据、不保存成功回执。
func TestGMItemAddRejected(t *testing.T) {
	p := newGrantPlayer(t)
	p.SetAssetMgr(asset.New(map[uint64]int64{testEssenceID: math.MaxInt64}))
	for line, want := range map[string]string{
		"item.add 5001": "invalid", "item.add 5001 -1": "invalid", "item.add 5001 0": "invalid",
		"item.add 5001 10001": "invalid", "item.add 4077 10001": "invalid", "item.add 2001 100000001": "invalid",
		"item.add 2001 1": "invalid_balance", "item.add bad 1": "invalid_item", "item.add 0 1": "invalid_item",
		"item.add 5002 1": "invalid_item", "item.add 6001 1": "invalid_item", "item.add 9999 1": "invalid_item",
		"asset.adjust 5001 1": "invalid_item",
	} {
		got := gm.Execute(p, gm.Request{Task: "grant", Line: line})
		if got.Code != want || got.WaitForSave || got.AssetsChanged || p.IsDirty() || len(p.GMReceipts) != 0 {
			t.Fatalf("无效指令 %q 处理异常 %+v", line, got)
		}
	}
	if p.GetAssetMgr().Get(testEssenceID) != math.MaxInt64 || p.GetAssetMgr().PackChanges() != nil ||
		len(p.GetSoulJadeMgr().GetItems()) != 0 || len(p.GetEquipmentMgr().GetItems()) != 0 {
		t.Fatal("失败后玩家资产发生了变化")
	}
}

// TestSingleInstanceGrant 验证单件装备和魂玉由各自管理器入包，初始化正确且只标记一次存盘。
func TestSingleInstanceGrant(t *testing.T) {
	p := newGrantPlayer(t)
	p.SetAssetMgr(nil)
	revision := p.Revision()
	if code := assets.AddItem(p, 4077, 1); code != pb_common.ErrCode_OK || p.Revision() != revision+1 {
		t.Fatalf("单件装备发放异常 %v", code)
	}
	equips := p.GetEquipmentMgr().GetItems()
	if len(equips) != 1 || equips[0].GetID() == "" || equips[0].GetConfigID() != 4077 ||
		equips[0].GetSlot() != 3 || equips[0].GetLevel() != 4 {
		t.Fatalf("装备初始数据错误 %v", equips)
	}
	duplicate := *equips[0]
	duplicate.Level++
	if p.GetEquipmentMgr().AddItem(&duplicate) || p.GetEquipmentMgr().GetItems()[0] != equips[0] {
		t.Fatal("重复的装备实例编号覆盖了原装备")
	}
	rewards := []*pb_common.RewardItem{{Id: testSoulJadeID, Count: 1}}
	if code := assets.GrantRewards(p, rewards); code != pb_common.ErrCode_OK || p.Revision() != revision+2 {
		t.Fatalf("单条魂玉奖励发放异常 %v", code)
	}
	jades := p.GetSoulJadeMgr()
	if len(jades.GetItems()) != 1 || len(jades.GetSlots()) != 0 || p.GetAssetMgr() != nil {
		t.Fatal("单件奖励改变了其他模块或自动镶嵌")
	}
	p.SetDirty(false)
	p.EquipmentMgr, p.SoulJadeMgr = nil, nil
	if code := assets.AddItem(p, 4077, 1); code != pb_common.ErrCode_EQUIPMENT_UNAVAILABLE {
		t.Fatalf("装备模块缺失时返回 %v", code)
	}
	if code := assets.AddItem(p, testSoulJadeID, 1); code != pb_common.ErrCode_LOADOUT_UNAVAILABLE {
		t.Fatalf("魂玉模块缺失时返回 %v", code)
	}
	if p.IsDirty() || p.Revision() != revision+2 || p.GetAssetMgr() != nil {
		t.Fatal("发放失败时意外修改了玩家数据")
	}
}

// TestFreeSingleTrade 验证无扣费活动直接按奖励快照发放，保留活动约定的错误码。
func TestFreeSingleTrade(t *testing.T) {
	p := newGrantPlayer(t)
	// 4091 有装备定义，测试用 ItemCfg 未登记该编号。
	tx := &ipb.ActvAssetTrade{UID: testUID, ActvID: 1, Sequence: 1,
		Rewards: []*ipb.ActvAssetReward{{Type: asset.ItemTypeEquipment, ID: 4091, Count: 1}}}
	revision := p.Revision()
	if code := assets.ApplyAssetTrade(p, tx); code != pb_common.ErrCode_OK || p.GetEquipmentMgr().CountByConfigID(4091) != 1 ||
		p.Revision() != revision+1 || p.GetAssetMgr().PackChanges() != nil {
		t.Fatalf("单条活动奖励发放异常 %v", code)
	}
	p.SetDirty(false)
	p.EquipmentMgr = nil
	tx.Sequence++
	if code := assets.ApplyAssetTrade(p, tx); code != pb_common.ErrCode_CONFIG_UNAVAILABLE || p.IsDirty() {
		t.Fatalf("活动装备不可用时返回 %v", code)
	}
}

// TestGrantMixedRewards 验证无效条目、跨类型数量超限和余额溢出时整批奖励均不生效。
func TestGrantMixedRewards(t *testing.T) {
	p := newGrantPlayer(t)
	rewards := []*pb_common.RewardItem{{Id: testEssenceID, Count: 7}, {Id: 4077, Count: 1}, {Id: testSoulJadeID, Count: 2}}
	for _, last := range []*pb_common.RewardItem{
		{Id: 5002, Count: 1}, {Id: testSoulJadeID, Count: assets.MaxRewardInstances - 2},
		{Id: testEssenceID, Count: math.MaxInt64}, nil,
	} {
		if code := assets.GrantRewards(p, append(rewards, last)); code == pb_common.ErrCode_OK || p.IsDirty() ||
			p.GetAssetMgr().Get(testEssenceID) != 0 || len(p.GetEquipmentMgr().GetItems()) != 0 || len(p.GetSoulJadeMgr().GetItems()) != 0 {
			t.Fatalf("错误的末条奖励导致部分发放 %v", last)
		}
	}
	p.SetAssetMgr(asset.New(map[uint64]int64{testEssenceID: math.MaxInt64}))
	if code := assets.GrantRewards(p, rewards); code != pb_common.ErrCode_PARAM || p.IsDirty() ||
		p.GetAssetMgr().Get(testEssenceID) != math.MaxInt64 || len(p.GetEquipmentMgr().GetItems()) != 0 || len(p.GetSoulJadeMgr().GetItems()) != 0 {
		t.Fatalf("余额溢出时发放了部分奖励 %v", code)
	}
	p.SetAssetMgr(nil)
	if code := assets.GrantRewards(p, rewards); code != pb_common.ErrCode_OK || !p.IsDirty() ||
		p.GetAssetMgr().Get(testEssenceID) != 7 || len(p.GetEquipmentMgr().GetItems()) != 1 ||
		len(p.GetSoulJadeMgr().GetItems()) != 2 || len(p.GetSoulJadeMgr().GetSlots()) != 0 {
		t.Fatalf("混合奖励发放错误 %v", code)
	}
}

// TestTradeSoulJade 验证活动交易在魂玉模块不可用时不扣款，恢复后才结算。
func TestTradeSoulJade(t *testing.T) {
	p := newGrantPlayer(t)
	p.SetAssetMgr(asset.New(map[uint64]int64{testEssenceID: 10}))
	tx := &ipb.ActvAssetTrade{UID: testUID, ActvID: 100, Sequence: 1, CostID: testEssenceID, CostCount: 3,
		Rewards: []*ipb.ActvAssetReward{{Type: asset.ItemTypeSoulJade, ID: testSoulJadeID, Count: 1}}}
	mgr := p.SoulJadeMgr
	p.SoulJadeMgr = nil
	if code := assets.ApplyAssetTrade(p, tx); code != pb_common.ErrCode_LOADOUT_UNAVAILABLE ||
		p.IsDirty() || p.GetAssetMgr().Get(testEssenceID) != 10 || p.GetAssetMgr().PackChanges() != nil {
		t.Fatalf("魂玉未入包却扣除了资源 %v", code)
	}
	p.SoulJadeMgr = mgr
	if code := assets.ApplyAssetTrade(p, tx); code != pb_common.ErrCode_OK || p.GetAssetMgr().Get(testEssenceID) != 7 ||
		len(mgr.GetItems()) != 1 || !p.IsDirty() {
		t.Fatalf("魂玉交易未正确结算 %v", code)
	}
}
