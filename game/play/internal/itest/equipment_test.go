package itest

import (
	"testing"

	"github.com/gogu-x/gogs/def"
	playinternal "github.com/gogu-x/gogs/game/play/internal"
	"github.com/gogu-x/gogs/game/play/internal/core"
	"github.com/gogu-x/gogs/game/play/internal/player"
	"github.com/gogu-x/gogs/game/play/internal/player/equipment"
	"github.com/gogu-x/gogs/game/play/internal/player/role"
	"github.com/gogu-x/gogs/glconf"
	"github.com/gogu-x/gogs/ipb"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
	"github.com/gogu-x/gogs/pb/cspb/pb_equipment"
	"github.com/gogu-x/tree"
)

// installEquipmentConfig 安装两个槽位和三件装备的配置，并在测试结束时恢复原配置。
func installEquipmentConfig(t *testing.T) {
	t.Helper()
	installBuffConfig(t)
	previousSlots := glconf.GetAllEquipmentSlotCfg()
	previousItems := glconf.GetAllBattleEquipCfg()
	t.Cleanup(func() {
		_ = glconf.SetEquipmentSlotCfgForTest(previousSlots)
		_ = glconf.SetBattleEquipCfgForTest(previousItems)
	})
	if err := glconf.SetEquipmentSlotCfgForTest([]*glconf.EquipmentSlotCfg{{CfgID: 1, Name: "武器"}, {CfgID: 3, Name: "身体"}}); err != nil {
		t.Fatal(err)
	}
	if err := glconf.SetBattleEquipCfgForTest([]*glconf.BattleEquipCfg{
		{CfgID: 4077, Slot: 3, InitialLevel: 4, Modifier: []*pb_common.TypIDVal{{Typ: "buff", Id: buffHP, Val: 25}, {Typ: "buff", Id: buffAttack, Val: 7}}},
		{CfgID: 4078, Slot: 3, InitialLevel: 2},
		{CfgID: 4091, Slot: 1, InitialLevel: 3},
	}); err != nil {
		t.Fatal(err)
	}
}

// TestChangeRoleEquipment 验证换装按配置槽位校验，成功时返回最新装备和属性词条并同步属性管理器，失败时只返回错误码。
func TestChangeRoleEquipment(t *testing.T) {
	installEquipmentConfig(t)
	agent := newRecorder(def.SessionAgentName(testUID))
	spawnRecorder(t, agent)

	data := player.NewPlayerData(testUID)
	data.GetRoleMgr().SetCharacter(&role.Role{ID: "role-42", ConfigID: 1, Level: 1})
	data.GetEquipmentMgr().AddItem(&equipment.Item{ID: "armor", ConfigID: 4077, Level: 9})
	data.GetEquipmentMgr().AddItem(&equipment.Item{ID: "robe", ConfigID: 4078, Level: 2})
	actor := &core.PlayerActor{UID: testUID, Player: data, Boot: playinternal.InitRoutes}
	pid := tree.SpawnOne(actor)
	t.Cleanup(func() { tree.Stop(pid) })
	tree.Send(pid, &ipb.PlayerSessionOpened{UID: testUID, Generation: 1})

	change := func(requestID uint64, slot int32, id string) *pb_equipment.ChangeRoleEquipmentAck {
		t.Helper()
		req := &pb_equipment.ChangeRoleEquipmentReq{UID: testUID, RequestId: requestID, Slot: pb_equipment.EquipSlot(slot), EquipmentId: id}
		tree.Send(pid, &ipb.PlayerInbound{UID: testUID, Generation: 1, Message: req})
		return receive[*ipb.PushToMsg](t, agent).Msg.(*pb_equipment.ChangeRoleEquipmentAck)
	}

	if ack := change(1, 1, "armor"); ack.GetCode() != pb_common.ErrCode_INVALID_SLOT || ack.GetData() != nil {
		t.Fatalf("槽位与配置不符时应只返回错误码: %v", ack)
	}
	if ack := change(2, 3, "missing"); ack.GetCode() != pb_common.ErrCode_ITEM_NOT_OWNED || ack.GetData() != nil {
		t.Fatalf("未拥有装备时应只返回错误码: %v", ack)
	}
	ack := change(3, 3, "armor")
	if got := buffValues(ack.GetData().GetBuffs()); ack.GetCode() != pb_common.ErrCode_OK || ack.GetRequestId() != 3 || got[buffHP] != 25 || got[buffAttack] != 7 {
		t.Fatalf("穿戴结果错误: %v", ack)
	}
	if got := buffValues(data.GetAttrMgr().Totals()); got[buffHP] != 25 || got[buffAttack] != 7 {
		t.Fatalf("穿戴后属性管理器未加入装备词条: %v", got)
	}
	ack = change(4, 3, "robe")
	if ack.GetCode() != pb_common.ErrCode_OK || len(ack.GetData().GetBuffs()) != 0 || len(data.GetAttrMgr().Totals()) != 0 {
		t.Fatalf("同槽位换装未删除原装备词条: %v", ack)
	}
	if character, _ := data.GetRoleMgr().GetCharacter(); len(character.GetEquipmentIDs()) != 1 || character.GetEquipmentIDs()[0] != "robe" {
		t.Fatalf("角色穿戴列表错误: %v", character.GetEquipmentIDs())
	}
	change(6, 3, "armor")
	if ack = change(5, 3, ""); ack.GetCode() != pb_common.ErrCode_OK || len(ack.GetData().GetBuffs()) != 0 || len(data.GetAttrMgr().Totals()) != 0 {
		t.Fatalf("卸下装备失败: %v", ack)
	}
}
