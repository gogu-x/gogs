package itest

import (
	"testing"
	"time"

	"github.com/gogu-x/gogs/def"
	playinternal "github.com/gogu-x/gogs/game/play/internal"
	"github.com/gogu-x/gogs/game/play/internal/core"
	"github.com/gogu-x/gogs/game/play/internal/logic"
	jadelogic "github.com/gogu-x/gogs/game/play/internal/logic/souljade"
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
