package itest

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/gogu-x/gogs/conf"
	"github.com/gogu-x/gogs/game/battle"
	playinternal "github.com/gogu-x/gogs/game/play/internal"
	"github.com/gogu-x/gogs/game/play/internal/core"
	"github.com/gogu-x/gogs/game/play/internal/ctl/ctl_battle"
	"github.com/gogu-x/gogs/game/play/internal/logic"
	"github.com/gogu-x/gogs/game/play/internal/logic/combat"
	"github.com/gogu-x/gogs/game/play/internal/player/cultivation"
	"github.com/gogu-x/gogs/game/play/internal/player/equipment"
	"github.com/gogu-x/gogs/game/play/internal/player/role"
	"github.com/gogu-x/gogs/glconf"
	"github.com/gogu-x/gogs/pb/cspb/pb_battle"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
	"github.com/gogu-x/tree"
	"google.golang.org/protobuf/proto"
)

// TestStartAckUsesDeclaredCodes 验证战斗创建结果映射为协议错误码，失败时不携带战斗编号。
func TestStartAckUsesDeclaredCodes(t *testing.T) {
	for _, test := range []struct {
		name  string
		value interface{}
		err   error
		code  pb_common.ErrCode
	}{
		{"success", battle.State{BattleID: "current"}, nil, pb_common.ErrCode_OK},
		{"deadline", battle.State{}, fmt.Errorf("wrapped: %w", context.DeadlineExceeded), pb_common.ErrCode_BATTLE_TIMEOUT},
		{"actor timeout", nil, tree.ErrTimeout, pb_common.ErrCode_BATTLE_TIMEOUT},
		{"unavailable", nil, battle.ErrUnavailable, pb_common.ErrCode_BATTLE_UNAVAILABLE},
		{"invalid request", nil, battle.ErrInvalidRequest, pb_common.ErrCode_INVALID_BATTLE_REQUEST},
		{"active", battle.State{BattleID: "active"}, fmt.Errorf("wrapped: %w", battle.ErrInProgress), pb_common.ErrCode_BATTLE_IN_PROGRESS},
		{"failure", nil, errors.New("private backend details"), pb_common.ErrCode_BATTLE_CREATE_FAILED},
		{"invalid response", nil, nil, pb_common.ErrCode_BATTLE_CREATE_FAILED},
	} {
		t.Run(test.name, func(t *testing.T) {
			ack := ctl_battle.StartAck(test.value, test.err)
			if ack.GetCode() != test.code {
				t.Fatalf("ack=%v want code=%v", ack, test.code)
			}
			if test.code != pb_common.ErrCode_OK && ack.GetBattleId() != "" {
				t.Fatalf("失败回包不应携带战斗编号: %v", ack)
			}
		})
	}
}

// TestBuildTowerRequestUsesServerState 验证爬塔战斗只取服务端角色、境界、装备和层数，并覆盖客户端身份信息且不修改入参。
func TestBuildTowerRequestUsesServerState(t *testing.T) {
	oldSkills := glconf.GetAllBattleSkillCfg()
	t.Cleanup(func() { _ = glconf.SetBattleSkillCfgForTest(oldSkills) })
	if err := glconf.SetBattleSkillCfgForTest([]*glconf.BattleSkillCfg{{CfgID: 3, SkillType: glconf.SkillActive}}); err != nil {
		t.Fatal(err)
	}
	oldServerID, oldNodeID := conf.ServerID, conf.NodeId
	conf.ServerID, conf.NodeId = 3, 4
	t.Cleanup(func() { conf.ServerID, conf.NodeId = oldServerID, oldNodeID })

	p := logic.NewPlayerData(99)
	p.SetCultivationMgr(cultivation.New(12, 0))
	p.GetRoleMgr().SetCharacter(&role.Role{
		ID: "role-99", ConfigID: 1, Level: 8, Star: 2, Breakthrough: 1,
		Skills: []role.Skill{{ConfigID: 3, Level: 3}}, EquipmentIDs: []string{"equip-1"},
	})
	p.GetEquipmentMgr().AddItem(&equipment.Item{ID: "equip-1", ConfigID: 4007, Level: 3, RefineLevel: 2})
	incoming := &pb_battle.StartBattleReq{UID: 123, ServerID: 456, SourceNodeId: 789, BattleType: pb_battle.BattleType_BATTLE_TYPE_PVP, MonsterGroupConfigId: 999}
	incoming.AttackerRoles = []*pb_battle.Role{{
		CultivationRealmId: 20, Skills: []*pb_battle.RoleSkill{{SkillConfigId: 1101, Level: 20}},
	}}
	original := proto.Clone(incoming)

	request, code := combat.BuildTowerRequest(p, incoming)
	if code != pb_common.ErrCode_OK {
		t.Fatal(code)
	}
	if request.GetUID() != 99 || request.GetServerID() != 3 || request.GetSourceNodeId() != 4 {
		t.Fatalf("source header = uid:%d server:%d node:%d", request.GetUID(), request.GetServerID(), request.GetSourceNodeId())
	}
	if request.GetBattleType() != pb_battle.BattleType_BATTLE_TYPE_TOWER || request.GetMonsterGroupConfigId() != p.GetTowerMgr().GetLayer() || request.GetBusinessId() != "tower-99-1" {
		t.Fatalf("爬塔请求未使用服务端层数: %v", request)
	}
	attackers := request.GetAttackerRoles()
	if len(attackers) != 1 || attackers[0].GetRoleId() != "role-99" || attackers[0].GetLevel() != 8 || attackers[0].GetCultivationRealmId() != 12 ||
		len(attackers[0].GetSkills()) != 1 || attackers[0].GetSkills()[0].GetSkillConfigId() != 3 || attackers[0].GetSkills()[0].GetLevel() != 3 ||
		len(attackers[0].GetEquips()) != 1 || attackers[0].GetEquips()[0].GetEquipConfigId() != 4007 || attackers[0].GetEquips()[0].GetRefineLevel() != 2 {
		t.Fatalf("attacker roles = %#v", attackers)
	}
	if !proto.Equal(incoming, original) {
		t.Fatalf("incoming request was mutated: %#v", incoming)
	}

	p.GetRoleMgr().SetCharacter(&role.Role{ID: "role-99", EquipmentIDs: []string{"missing"}})
	if _, code := combat.BuildTowerRequest(p, incoming); code != pb_common.ErrCode_EQUIPMENT_UNAVAILABLE {
		t.Fatalf("缺失装备应返回错误码, got %v", code)
	}
}

// towerLayer 读取玩家 Actor 内的当前爬塔层数。
type towerLayer struct{}

// TestTowerAdvancesOnlyOnOwnTowerWin 验证只有当前玩家参与的爬塔胜利结算会推进层数。
func TestTowerAdvancesOnlyOnOwnTowerWin(t *testing.T) {
	pid := spawnPlayerActor(t, func(actor *core.PlayerActor) {
		playinternal.InitRoutes(actor)
		playinternal.InitEvent(actor)
		core.RegisterSysMsg(actor, (*towerLayer)(nil), func(ctx *core.Context, _ *towerLayer) {
			ctx.Response(ctx.GetPlayer().GetTowerMgr().GetLayer(), nil)
		})
	})
	layer := func() int32 {
		t.Helper()
		value, err := tree.Request(pid, &towerLayer{}).AwaitTimeout(time.Second)
		if err != nil {
			t.Fatal(err)
		}
		return value.(int32)
	}
	settle := func(id string, battleType pb_battle.BattleType, outcome pb_battle.BattleOutcome, uid uint64) {
		tree.Send(pid, &battle.Settlement{BattleID: id, BattleType: battleType, Outcome: outcome, Participants: []battle.Participant{{UID: uid}}})
	}
	tower, win := pb_battle.BattleType_BATTLE_TYPE_TOWER, pb_battle.BattleOutcome_BATTLE_OUTCOME_ATTACKER_WIN

	settle("lose", tower, pb_battle.BattleOutcome_BATTLE_OUTCOME_DEFENDER_WIN, testUID)
	settle("pvp", pb_battle.BattleType_BATTLE_TYPE_PVP, win, testUID)
	settle("other", tower, win, testUID+1)
	tree.Send(pid, &battle.Settlement{})
	if got := layer(); got != 1 {
		t.Fatalf("非本人爬塔胜利不应推进层数, layer=%v", got)
	}
	settle("win", tower, win, testUID)
	if got := layer(); got != 2 {
		t.Fatalf("爬塔胜利未推进层数, layer=%v", got)
	}
}
