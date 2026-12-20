package internal

import (
	"testing"
	"time"

	"github.com/gogu-x/gogs/battle/battle/internal/battleconfig"
	"github.com/gogu-x/gogs/battle/battle/internal/engine"
	"github.com/gogu-x/gogs/glconf"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
	common "github.com/gogu-x/gogs/pb/cspb/pb_common"
	"google.golang.org/protobuf/proto"
)

// TestRealmEncounter 验证按点位指定的怪物组开战、只允许原玩家同步快照，并保留秘境结算类型。
func TestRealmEncounter(t *testing.T) {
	roles, skills, equips := glconf.GetAllBattleRoleCfg(), glconf.GetAllBattleSkillCfg(), glconf.GetAllBattleEquipCfg()
	monsters, groups, rules := glconf.GetAllBattleMonsterCfg(), glconf.GetAllBattleMonsterGroupCfg(), glconf.GetAllBattleRuleCfg()
	t.Cleanup(func() {
		if err := glconf.SetBattleConfigsForTest(roles, skills, equips, monsters, groups, rules); err != nil {
			t.Error(err)
		}
	})
	const realm = pb.BattleType_BATTLE_TYPE_REALM
	if err := glconf.SetBattleConfigsForTest(
		[]*glconf.BattleRoleCfg{{CfgID: 1, MaxHP: 1000, Attack: 1000, Speed: 100, DefaultPosition: 1, BasicSkillID: 1}},
		[]*glconf.BattleSkillCfg{{CfgID: 1, TargetRule: int32(pb.TargetRule_TARGET_RULE_ENEMY_SINGLE), Effects: []*common.TypIDVal{{Typ: "battle_damage", Pro: 1000}}}},
		nil, []*glconf.BattleMonsterCfg{{CfgID: 7, MaxHP: 100, Attack: 10, Speed: 100, BasicSkillID: 1}},
		[]*glconf.BattleMonsterGroupCfg{{CfgID: 31, Members: []*common.TypIDVal{{Typ: "battle_monster", Id: 7, Val: 1}}}},
		[]*glconf.BattleRuleCfg{{BattleType: int32(realm), ATBThreshold: 1000, CritMultiplierPermille: 1500}},
	); err != nil {
		t.Fatal(err)
	}
	req := &pb.StartBattleReq{
		UID: 12, ServerID: 1, SourceNodeId: 2, BattleType: realm, RealmId: "bamboo", RealmPointId: 4,
		MonsterGroupConfigId: 31, AttackerRoles: []*pb.Role{{RoleId: "hero", RoleConfigId: 1}},
	}
	compiler := battleconfig.NewDefault()
	for _, alter := range []func(*pb.StartBattleReq){
		func(r *pb.StartBattleReq) { r.AllowJoin = true },
		func(r *pb.StartBattleReq) { r.JoinBattleId = "other" },
		func(r *pb.StartBattleReq) { r.InitialMembers = []*pb.InitialBattleMember{{Uid: 23}} },
		func(r *pb.StartBattleReq) { r.RealmPointId = 0 },
		func(r *pb.StartBattleReq) { r.RealmId = "" },
	} {
		bad := proto.Clone(req).(*pb.StartBattleReq)
		alter(bad)
		if _, err := compiler.Compile("invalid", 1, bad); err == nil {
			t.Fatalf("错误接受非法秘境请求 %v", bad)
		}
	}
	setup, err := compiler.Compile("encounter", 1, req)
	if err != nil {
		t.Fatal(err)
	}
	b, err := engine.NewBattle(setup)
	if err != nil {
		t.Fatal(err)
	}
	var snapshot *pb.BattleCreatedNtf
	var rejected int
	actor := NewBattleActor(Params{BattleID: b.ID(), Battle: b, Request: req, UID: 12, Source: Source{ServerID: 1, NodeID: 2},
		Notifier: NotifyFunc(func(source Source, message proto.Message) error {
			if msg, ok := message.(*pb.BattleCreatedNtf); ok {
				if snapshot != nil || source != (Source{ServerID: 1, NodeID: 2}) || msg.GetUid() != req.GetUID() {
					t.Fatalf("快照发送对象错误 %v %v", source, msg)
				}
				snapshot = msg
			}
			if failure, ok := message.(*pb.BattleAdmissionFailedNtf); ok && failure.GetCode() == common.ErrCode_INVALID_BATTLE_REQUEST {
				rejected++
			}
			return nil
		}),
	})
	actor.initMembers()
	actor.live = &liveBattle{start: time.Now()}
	sync := proto.Clone(req).(*pb.StartBattleReq)
	sync.JoinBattleId = b.ID()
	for _, alter := range []func(*pb.StartBattleReq){
		func(r *pb.StartBattleReq) { r.UID++ },
		func(r *pb.StartBattleReq) { r.SourceNodeId++ },
		func(r *pb.StartBattleReq) { r.RealmId = "lake" },
		func(r *pb.StartBattleReq) { r.RealmPointId++ },
	} {
		bad := proto.Clone(sync).(*pb.StartBattleReq)
		alter(bad)
		actor.join(nil, bad)
	}
	if rejected != 4 || snapshot != nil || len(actor.members) != 1 {
		t.Fatalf("错误允许加入秘境，拒绝 %d 次，快照 %v", rejected, snapshot)
	}
	actor.join(nil, sync)
	if len(snapshot.GetUnits()) != 2 || snapshot.GetUnits()[1].GetInstanceId() != "monster-7-1" ||
		len(snapshot.GetControls()) != 1 || !snapshot.GetControls()[0].GetCanGuard() {
		t.Fatalf("秘境怪物或格挡能力不符合预期 %v", snapshot)
	}
	ack := b.ApplyInput(&pb.BattleInputReq{BattleId: b.ID(), UnitId: "hero", SkillId: "1", Sequence: 1}, pb.BattleTeam_BATTLE_TEAM_ATTACKER)
	if ack.GetCode() != common.ErrCode_OK {
		t.Fatal(ack)
	}
	result, err := b.Finalize()
	if err != nil || result.BattleType != realm || result.Outcome != pb.BattleOutcome_BATTLE_OUTCOME_ATTACKER_WIN {
		t.Fatalf("秘境战斗未正确结束 result=%v err=%v", result, err)
	}
}
