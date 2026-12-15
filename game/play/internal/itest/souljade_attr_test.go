package itest

import (
	"testing"

	"github.com/gogu-x/gogs/def"
	playinternal "github.com/gogu-x/gogs/game/play/internal"
	"github.com/gogu-x/gogs/game/play/internal/core"
	"github.com/gogu-x/gogs/game/play/internal/logic"
	"github.com/gogu-x/gogs/game/play/internal/player/attr"
	"github.com/gogu-x/gogs/game/play/internal/player/souljade"
	"github.com/gogu-x/gogs/glconf"
	"github.com/gogu-x/gogs/ipb"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
	"github.com/gogu-x/gogs/pb/cspb/pb_souljade"
	"github.com/gogu-x/tree"
)

// TestSoulJadeAttrsFollowEquipUpgradeRefineAndUnequip 验证魂玉镶嵌、升级、洗练、卸下时属性管理器同步替换或删除对应词条，玩家加载时按镶嵌状态重建。
func TestSoulJadeAttrsFollowEquipUpgradeRefineAndUnequip(t *testing.T) {
	installSoulJadeConfig(t)
	// 洗练数值固定为 50，洗练池为攻击加成和防御加成
	if err := glconf.SetSoulJadeLevelCfgForTest([]*glconf.SoulJadeLevelCfg{
		{CfgID: 1, UpgradeCost: 10, RefineCost: 1, AffixCount: 1, NewAffixPermille: 5, RefineMinPermille: 50, RefineMaxPermille: 100, AllowedAttributes: []int32{buffAttackPermille, buffDefPermille}},
		{CfgID: 2, AffixCount: 1, UpgradePermille: 5, NewAffixPermille: 5, RefineMinPermille: 50, RefineMaxPermille: 50, AllowedAttributes: []int32{buffAttackPermille, buffDefPermille}},
	}); err != nil {
		t.Fatal(err)
	}
	agent := newRecorder(def.SessionAgentName(testUID))
	spawnRecorder(t, agent)

	data := logic.NewPlayerData(testUID)
	data.GetAssetMgr().Add(testEssenceID, 10)
	data.GetAssetMgr().PackChanges()
	if !data.GetSoulJadeMgr().AddItem(&souljade.Item{ID: "a", ConfigID: testSoulJadeID, Level: 1, Affixes: []*souljade.Affix{{Attribute: buffAttackPermille, Permille: 10}}}) {
		t.Fatal("初始化测试魂玉失败")
	}
	if !data.GetSoulJadeMgr().AddItem(&souljade.Item{ID: "m", ConfigID: testSoulJadeID, Level: 1, Affixes: []*souljade.Affix{{Attribute: buffAttackPermille, Permille: 10}}}) {
		t.Fatal("初始化测试魂玉失败")
	}
	actor := &core.PlayerActor{UID: testUID, Player: data, Boot: playinternal.InitRoutes}
	pid := tree.SpawnOne(actor)
	t.Cleanup(func() { tree.Stop(pid) })
	tree.Send(pid, &ipb.PlayerSessionOpened{UID: testUID, Generation: 1})

	send := func(message interface{}) interface{} {
		t.Helper()
		tree.Send(pid, &ipb.PlayerInbound{UID: testUID, Generation: 1, Message: message})
		return receive[*ipb.PushToMsg](t, agent).Msg
	}
	jadeBuffs := func() map[int32]int64 { return buffValues(data.GetAttrMgr().TotalsOf(attr.KindSoulJade)) }

	if ack := send(&pb_souljade.ChangeRoleSoulJadeReq{UID: testUID, RequestId: 1, Slot: 1, InstanceId: "a"}).(*pb_souljade.ChangeRoleSoulJadeAck); ack.GetCode() != pb_common.ErrCode_OK {
		t.Fatal(ack)
	} else if got := buffValues(ack.GetData().GetBuffs()); len(got) != 1 || got[buffAttackPermille] != 10 {
		t.Fatalf("镶嵌后回包词条错误: %v", got)
	}

	if ack := send(&pb_souljade.UpgradeRoleSoulJadeReq{UID: testUID, RequestId: 2, InstanceId: "a"}).(*pb_souljade.UpgradeRoleSoulJadeAck); ack.GetCode() != pb_common.ErrCode_OK {
		t.Fatal(ack)
	}
	receive[*ipb.PushToMsg](t, agent) // 玉髓变化推送
	if got := jadeBuffs(); len(got) != 1 || got[buffAttackPermille] != 15 {
		t.Fatalf("升级后词条数值未更新: %v", got)
	}

	// 已镶嵌的魂玉不能作为材料，两件实例和属性都应保持原样。
	revision := data.Revision()
	rejected := send(&pb_souljade.RefineRoleSoulJadeReq{UID: testUID, TargetInstanceId: "m", MaterialInstanceId: "a", Attribute: buffAttackPermille}).(*pb_souljade.RefineRoleSoulJadeAck)
	mgr := data.GetSoulJadeMgr()
	if rejected.GetCode() != pb_common.ErrCode_INVALID_ITEM_STATE || data.Revision() != revision ||
		mgr.Item("m").GetAffixes()[0].GetPermille() != 10 || mgr.Item("a").GetAffixes()[0].GetPermille() != 15 {
		t.Fatalf("洗练失败应保留目标词条和材料: %v", rejected)
	}

	ack := send(&pb_souljade.RefineRoleSoulJadeReq{UID: testUID, RequestId: 3, TargetInstanceId: "a", MaterialInstanceId: "m", Attribute: buffAttackPermille}).(*pb_souljade.RefineRoleSoulJadeAck)
	if ack.GetCode() != pb_common.ErrCode_OK {
		t.Fatal(ack)
	}
	if mgr.Item("m") != nil {
		t.Fatal("洗练成功后材料实例仍在背包中")
	}
	affix := mgr.Item("a").GetAffixes()[0]
	if got := jadeBuffs(); len(got) != 1 || got[affix.GetAttribute()] != 50 || (affix.GetAttribute() != buffAttackPermille && got[buffAttackPermille] != 0) {
		t.Fatalf("洗练后旧词条未删除或新词条未加入: %v affix=%v", got, affix)
	}

	logic.RebuildAttrs(data)
	if got := jadeBuffs(); len(got) != 1 || got[affix.GetAttribute()] != 50 {
		t.Fatalf("按存档重建的词条与增量结果不一致: %v", got)
	}

	if ack := send(&pb_souljade.ChangeRoleSoulJadeReq{UID: testUID, RequestId: 4, Slot: 1}).(*pb_souljade.ChangeRoleSoulJadeAck); ack.GetCode() != pb_common.ErrCode_OK || len(ack.GetData().GetBuffs()) != 0 {
		t.Fatalf("卸下后回包仍有词条: %v", ack)
	}
	if got := jadeBuffs(); len(got) != 0 {
		t.Fatalf("卸下后词条未删除: %v", got)
	}
}
