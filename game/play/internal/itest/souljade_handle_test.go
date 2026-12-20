package itest

import (
	"slices"
	"testing"
	"time"

	"github.com/gogu-x/gogs/def"
	playinternal "github.com/gogu-x/gogs/game/play/internal"
	"github.com/gogu-x/gogs/game/play/internal/core"
	"github.com/gogu-x/gogs/game/play/internal/logic"
	"github.com/gogu-x/gogs/game/play/internal/logic/combat"
	jadelogic "github.com/gogu-x/gogs/game/play/internal/logic/souljade"
	"github.com/gogu-x/gogs/game/play/internal/player/role"
	"github.com/gogu-x/gogs/game/play/internal/player/souljade"
	"github.com/gogu-x/gogs/glconf"
	"github.com/gogu-x/gogs/ipb"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
	"github.com/gogu-x/gogs/pb/cspb/pb_souljade"
	"github.com/gogu-x/tree"
)

// testEssenceID 是测试使用的玉髓资源编号。
const testEssenceID = 2001

// testSoulJadeID 是测试使用的魂玉资源编号。
const testSoulJadeID = 5001

// installSoulJadeConfig 安装两级魂玉配置，并在测试结束时恢复原配置。
func installSoulJadeConfig(t *testing.T) {
	t.Helper()
	installBuffConfig(t)
	previousInit := glconf.GetAllLoadoutInitCfg()
	previousJades := glconf.GetAllSoulJadeCfg()
	previousEffects := glconf.GetAllSoulJadeEffectAffixCfg()
	previousLevels := glconf.GetAllSoulJadeLevelCfg()
	t.Cleanup(func() {
		_ = glconf.SetLoadoutInitCfgForTest(previousInit)
		_ = glconf.SetSoulJadeCfgForTest(previousJades)
		_ = glconf.SetSoulJadeEffectAffixCfgForTest(previousEffects)
		_ = glconf.SetSoulJadeLevelCfgForTest(previousLevels)
	})
	steps := []error{
		glconf.SetLoadoutInitCfgForTest([]*glconf.LoadoutInitCfg{{CfgID: 1, SoulJadeSlotCount: 3, EssenceItemID: testEssenceID}}),
		glconf.SetSoulJadeCfgForTest([]*glconf.SoulJadeCfg{{CfgID: testSoulJadeID, InitialAttribute: buffAttackPermille, InitialPermille: 10}}),
		glconf.SetSoulJadeEffectAffixCfgForTest(nil),
		glconf.SetSoulJadeLevelCfgForTest([]*glconf.SoulJadeLevelCfg{
			{CfgID: 1, UpgradeCost: 10, AffixCount: 1, NewAffixPermille: 5, RefineMinPermille: 1, RefineMaxPermille: 100, AllowedAttributes: []int32{buffAttackPermille}},
			{CfgID: 2, AffixCount: 1, UpgradePermille: 5, NewAffixPermille: 5, RefineMinPermille: 1, RefineMaxPermille: 100, AllowedAttributes: []int32{buffAttackPermille}},
		}),
	}
	for _, err := range steps {
		if err != nil {
			t.Fatal(err)
		}
	}
}

// TestUpgradeSoulJadeRepliesDataOnlyOnSuccess 验证魂玉升级成功时返回数据并推送玉髓变化，失败时只返回错误码且不推送资源。
func TestUpgradeSoulJadeRepliesDataOnlyOnSuccess(t *testing.T) {
	installSoulJadeConfig(t)
	agent := newRecorder(def.SessionAgentName(testUID))
	spawnRecorder(t, agent)

	data := logic.NewPlayerData(testUID)
	data.GetAssetMgr().Add(testEssenceID, 10)
	data.GetAssetMgr().PackChanges()
	if !data.GetSoulJadeMgr().AddItem(&souljade.Item{ID: "j1", ConfigID: testSoulJadeID, Level: 1, Affixes: []*souljade.Affix{{Attribute: buffAttackPermille, Permille: 10}}}) {
		t.Fatal("初始化测试魂玉失败")
	}
	actor := &core.PlayerActor{UID: testUID, Player: data, Boot: playinternal.InitRoutes}
	pid := tree.SpawnOne(actor)
	t.Cleanup(func() { tree.Stop(pid) })
	tree.Send(pid, &ipb.PlayerSessionOpened{UID: testUID, Generation: 1})

	upgrade := func(requestID uint64) *pb_souljade.UpgradeRoleSoulJadeAck {
		t.Helper()
		tree.Send(pid, &ipb.PlayerInbound{UID: testUID, Generation: 1, Message: &pb_souljade.UpgradeRoleSoulJadeReq{UID: testUID, RequestId: requestID, InstanceId: "j1"}})
		return receive[*ipb.PushToMsg](t, agent).Msg.(*pb_souljade.UpgradeRoleSoulJadeAck)
	}

	ok := upgrade(1)
	if ok.GetCode() != pb_common.ErrCode_OK || ok.GetRequestId() != 1 || ok.GetData() == nil {
		t.Fatalf("升级成功回包错误: %v", ok)
	}
	if ok.GetData().GetItems()[0].GetLevel() != 2 || ok.GetData().GetItems()[0].GetAffixes()[0].GetPermille() != 15 {
		t.Fatalf("升级结果错误: %v", ok.GetData())
	}
	assets := receive[*ipb.PushToMsg](t, agent).Msg.(*pb_common.AssetsNtf).GetAssets()
	if len(assets) != 1 || assets[0].GetId() != testEssenceID || assets[0].GetCount() != 0 {
		t.Fatalf("玉髓变化推送错误: %v", assets)
	}

	failed := upgrade(2)
	if failed.GetCode() != pb_common.ErrCode_MAX_LEVEL_REACHED || failed.GetRequestId() != 2 || failed.GetData() != nil {
		t.Fatalf("满级回包应只带错误码: %v", failed)
	}
	select {
	case extra := <-agent.received:
		t.Fatalf("失败时不应推送资源: %v", extra)
	case <-time.After(50 * time.Millisecond):
	}
}

// TestUpgradeWithZeroCost 验证旧存档缺少公共资源时可以完成免费升级。
func TestUpgradeWithZeroCost(t *testing.T) {
	installSoulJadeConfig(t)
	first := *glconf.GetValidSoulJadeLevel(1)
	first.UpgradeCost = 0
	if err := glconf.SetSoulJadeLevelCfgForTest([]*glconf.SoulJadeLevelCfg{&first, glconf.GetValidSoulJadeLevel(2)}); err != nil {
		t.Fatal(err)
	}
	p := logic.NewPlayerData(testUID)
	p.SetAssetMgr(nil)
	item := &souljade.Item{ID: "jade", ConfigID: testSoulJadeID, Level: 1, Affixes: []*souljade.Affix{{Attribute: buffAttackPermille, Permille: 10}}}
	p.GetSoulJadeMgr().AddItem(item)
	if code := jadelogic.Upgrade(p, item.GetID()); code != pb_common.ErrCode_OK || item.GetLevel() != 2 {
		t.Fatalf("免费升级失败: code=%v level=%v", code, item.GetLevel())
	}
}

// TestSoulJadeBranchAndPoolRequests 验证分支选择和组队洗练从玩家路由传到背包及下一场战斗快照。
func TestSoulJadeBranchAndPoolRequests(t *testing.T) {
	installCombatSnapshotConfig(t)
	for _, err := range []error{
		glconf.SetSoulJadeCfgForTest([]*glconf.SoulJadeCfg{{CfgID: 5001, InnateEffectID: 1101, BranchA: 1201, BranchB: 1202}}),
		glconf.SetBattlePassiveCfgForTest([]*glconf.BattlePassiveCfg{
			{CfgID: 1101, TriggerMode: glconf.PassiveTriggerJade, TriggerCooldownMS: 5000, Params: []int32{4, 8, 3000}},
			{CfgID: 1201, TriggerMode: glconf.PassiveTriggerJade, SourcePassiveIDs: []int32{1101}, Params: []int32{14, 2000}},
			{CfgID: 1202, TriggerMode: glconf.PassiveTriggerJade, SourcePassiveIDs: []int32{1101}, Params: []int32{2}},
			{CfgID: 2103, TriggerMode: glconf.PassiveTriggerJade, TriggerCooldownMS: 5000, Params: []int32{3000, 400}},
		}),
		glconf.SetSoulJadeEffectAffixCfgForTest([]*glconf.SoulJadeEffectAffixCfg{
			{CfgID: 1201, PassiveID: 1201, RollWeight: 1, Pool: glconf.SoulJadePoolBranch},
			{CfgID: 1202, PassiveID: 1202, RollWeight: 1, Pool: glconf.SoulJadePoolBranch},
			{CfgID: 2103, PassiveID: 2103, RollWeight: 1, Pool: glconf.SoulJadePoolTeam},
		}),
		glconf.SetSoulJadeLevelCfgForTest([]*glconf.SoulJadeLevelCfg{
			glconf.GetValidSoulJadeLevel(1),
			{CfgID: 10, AffixCount: 3, NewAffixPermille: 30, RefineMinPermille: 28, RefineMaxPermille: 36, AllowedAttributes: []int32{102, 202, 302}},
		}),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	p := logic.NewPlayerData(testUID)
	p.GetRoleMgr().SetCharacter(&role.Role{ID: "hero", ConfigID: 1})
	mgr := p.GetSoulJadeMgr()
	mgr.AddItem(&souljade.Item{ID: "a", ConfigID: 5001, Level: 10, Affixes: []*souljade.Affix{
		{Attribute: 202, Permille: 30}, {Attribute: 1201}, {Attribute: 302, Permille: 30},
	}})
	mgr.AddItem(&souljade.Item{ID: "m", ConfigID: 5001, Level: 1, Affixes: []*souljade.Affix{{Attribute: 202, Permille: 10}}})
	mgr.SetSlot(1, "a")
	h := newPlayerHarness(t, p)
	branch := h.send(&pb_souljade.RefineRoleSoulJadeReq{UID: testUID, RequestId: 7, TargetInstanceId: "a", Attribute: 1201, BranchId: 1202}).(*pb_souljade.RefineRoleSoulJadeAck)
	if branch.GetCode() != pb_common.ErrCode_OK || branch.GetRequestId() != 7 || len(branch.GetData().GetItems()) != 2 ||
		branch.GetData().GetItems()[0].GetAffixes()[1].GetAttribute() != 1202 {
		t.Fatalf("分支选择回包错误 %v", branch)
	}
	team := h.send(&pb_souljade.RefineRoleSoulJadeReq{UID: testUID, RequestId: 8, TargetInstanceId: "a", Attribute: 302, MaterialInstanceId: "m", Pool: 3, RefineAction: 1}).(*pb_souljade.RefineRoleSoulJadeAck)
	if team.GetCode() != pb_common.ErrCode_OK || team.GetRequestId() != 8 || len(team.GetData().GetItems()) != 1 ||
		team.GetData().GetItems()[0].GetAffixes()[2].GetAttribute() != 302 || team.GetData().GetItems()[0].GetPendingAffix().GetAttribute() != 2103 {
		t.Fatalf("组队洗练回包错误 %v", team)
	}
	if snapshot, code := combat.BuildRole(p.DeepCopy()); code != pb_common.ErrCode_OK ||
		!slices.Equal(snapshot.GetPassiveIds(), []int32{1101, 1202}) || buffValues(snapshot.GetBuffs())[302] != 30 {
		t.Fatalf("确认前不应替换原属性 %v %v", code, snapshot)
	}
	query := h.send(&pb_souljade.GetRoleSoulJadeReq{UID: testUID, RequestId: 10}).(*pb_souljade.GetRoleSoulJadeAck)
	pending := query.GetData().GetItems()[0]
	if pending.GetPendingMaterialId() != "m" || pending.GetPendingAttribute() != 302 || pending.GetPendingAffix().GetAttribute() != 2103 {
		t.Fatalf("重新拉取魂玉数据丢失待确认候选 %v", query)
	}
	confirm := h.send(&pb_souljade.RefineRoleSoulJadeReq{UID: testUID, RequestId: 9, TargetInstanceId: "a", Attribute: 302, MaterialInstanceId: "m", RefineAction: 2}).(*pb_souljade.RefineRoleSoulJadeAck)
	if confirm.GetCode() != pb_common.ErrCode_OK || confirm.GetRequestId() != 9 || len(confirm.GetData().GetItems()) != 1 ||
		confirm.GetData().GetItems()[0].GetPendingAffix() != nil || confirm.GetData().GetItems()[0].GetAffixes()[2].GetAttribute() != 2103 {
		t.Fatalf("组队洗练确认错误 %v", confirm)
	}
	if snapshot, code := combat.BuildRole(p.DeepCopy()); code != pb_common.ErrCode_OK ||
		!slices.Equal(snapshot.GetPassiveIds(), []int32{1101, 1202, 2103}) {
		t.Fatalf("开战快照被动错误 %v %v", code, snapshot)
	}
}
