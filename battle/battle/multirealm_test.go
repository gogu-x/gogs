package battle_test

import (
	"sync"
	"testing"
	"time"

	"github.com/gogu-x/gogs/battle/battle"
	"github.com/gogu-x/gogs/def"
	"github.com/gogu-x/gogs/glconf"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
	common "github.com/gogu-x/gogs/pb/cspb/pb_common"
	"github.com/gogu-x/tree"
	"github.com/google/uuid"
	"google.golang.org/protobuf/proto"
)

type battleEventSink struct {
	mu       sync.Mutex
	created  map[uint64]*pb.BattleCreatedNtf
	finished map[uint64]*pb.BattleFinishedNtf
}

// Notify 收集 BattleActor 发往不同归属区服 Game 节点的创建与终局消息。
func (s *battleEventSink) Notify(_ battle.Source, msg proto.Message) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch m := msg.(type) {
	case *pb.BattleCreatedNtf:
		s.created[m.GetUid()] = proto.Clone(m).(*pb.BattleCreatedNtf)
	case *pb.BattleFinishedNtf:
		s.finished[m.GetUid()] = proto.Clone(m).(*pb.BattleFinishedNtf)
	}
	return nil
}

// hasCreated 检查指定玩家是否已收到战斗创建或入场快照。
func (s *battleEventSink) hasCreated(uid uint64) (*pb.BattleCreatedNtf, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.created[uid]
	return c, ok
}

// finishedSnapshot 返回指定玩家收到的终局消息。
func (s *battleEventSink) finishedSnapshot(uid uint64) (*pb.BattleFinishedNtf, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, ok := s.finished[uid]
	return f, ok
}

// TestMultiRealmCoopBattleEngineAndCrossServerJoin 验证多人秘境战斗创建、异服队友中途加入助战、协同击杀与双服确认闭环。
func TestMultiRealmCoopBattleEngineAndCrossServerJoin(t *testing.T) {
	if err := glconf.SetBattleConfigsForTest(
		[]*glconf.BattleRoleCfg{
			{CfgID: 1, DefaultPosition: 1, MaxHP: 500, Attack: 80, Defense: 10, Speed: 1000, BasicSkillID: 1},
		},
		[]*glconf.BattleSkillCfg{
			{CfgID: 1, SkillID: 1, Name: "普攻", SkillType: 1, CastRule: "basic", TargetRule: 1, TriggerIDs: []int32{10}},
		},
		nil,
		[]*glconf.BattleMonsterCfg{
			{CfgID: 7, MaxHP: 120, Attack: 5, Defense: 0, Speed: 100, BasicSkillID: 1, AIFirstDelayMS: 5000},
		},
		[]*glconf.BattleMonsterGroupCfg{
			{CfgID: 7, Members: []*common.TypIDVal{{Typ: "battle_monster", Id: 7, Val: 1}}},
		},
		[]*glconf.BattleRuleCfg{
			{BattleType: int32(pb.BattleType_BATTLE_TYPE_MULTI_REALM), ATBThreshold: 1000, MaxDurationMS: 60000, CritChancePermille: 0, CritMultiplierPermille: 1500},
		},
	); err != nil {
		t.Fatalf("安装测试战斗配置失败: %v", err)
	}
	if err := glconf.SetBattleSkillRulesForTest(
		[]*glconf.BattleSkillTriggerCfg{
			{CfgID: 10, EventType: 1, Relation: 1, Priority: 100, CooldownPolicy: 1, ConditionIDs: []int32{1001}, EffectIDs: []int32{101}},
		},
		[]*glconf.BattleSkillConditionCfg{
			{CfgID: 1001, GroupID: 1, ConditionType: 53, RefID: 1},
		},
		[]*glconf.BattleSkillEffectCfg{
			{CfgID: 101, EffectType: 1, TargetRule: 1, Coefficient: 1000, Flat: 0},
		},
	); err != nil {
		t.Fatalf("安装测试技能规则失败: %v", err)
	}

	roomID := def.CrossRoomID(1, 1, uuid.NewString())
	battleID := def.BattleRoomID(1, 1, uuid.NewString())
	sink := &battleEventSink{
		created:  make(map[uint64]*pb.BattleCreatedNtf),
		finished: make(map[uint64]*pb.BattleFinishedNtf),
	}

	createReq := &pb.StartBattleReq{
		UID:                  1001,
		ServerID:             1,
		SourceNodeId:         1,
		BattleType:           pb.BattleType_BATTLE_TYPE_MULTI_REALM,
		AllowJoin:            true,
		RoomId:               roomID,
		RealmId:              "bamboo",
		RealmPointId:         1,
		MonsterGroupConfigId: 7,
		AttackerRoles:        []*pb.Role{{RoleId: "1001-role", RoleConfigId: 1}},
	}
	actor := battle.New(battle.Params{
		BattleID:      battleID,
		Seed:          42,
		Request:       createReq,
		UID:           1001,
		Source:        battle.Source{ServerID: 1, NodeID: 1},
		Reports:       battle.NewMemoryRepository(),
		Notifier:      sink,
		RetryDelay:    100 * time.Millisecond,
		RetryAttempts: 2,
	})
	pid := tree.SpawnOne(actor)
	t.Cleanup(func() {
		if _, ok := tree.Lookup(def.BattleActorName(battleID)); ok {
			tree.Stop(pid)
		}
	})

	deadline := time.Now().Add(time.Second)
	var p1Created *pb.BattleCreatedNtf
	for time.Now().Before(deadline) {
		if c, ok := sink.hasCreated(1001); ok {
			p1Created = c
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if p1Created == nil || len(p1Created.GetControls()) != 1 || !p1Created.GetControls()[0].GetCanGuard() {
		t.Fatalf("发起者未收到带架势权限的开战快照: %+v", p1Created)
	}

	// 异服（Server 2）队友中途加入助战（不同房间号应被拒绝，相同房间与点位成功加入）。
	wrongRoomReq := &pb.StartBattleReq{
		UID:                  2002,
		ServerID:             2,
		SourceNodeId:         1,
		BattleType:           pb.BattleType_BATTLE_TYPE_MULTI_REALM,
		JoinBattleId:         battleID,
		RoomId:               def.CrossRoomID(1, 1, uuid.NewString()),
		RealmId:              "bamboo",
		RealmPointId:         1,
		MonsterGroupConfigId: 7,
		AttackerRoles:        []*pb.Role{{RoleId: "2002-role", RoleConfigId: 1}},
	}
	tree.Send(pid, wrongRoomReq)
	time.Sleep(15 * time.Millisecond)
	if _, joinedWrong := sink.hasCreated(2002); joinedWrong {
		t.Fatal("不同房间的加入请求不应被多人秘境战斗接受")
	}

	joinReq := proto.Clone(wrongRoomReq).(*pb.StartBattleReq)
	joinReq.RoomId = roomID
	tree.Send(pid, joinReq)

	var p2Created *pb.BattleCreatedNtf
	deadline = time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if c, ok := sink.hasCreated(2002); ok {
			p2Created = c
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if p2Created == nil || len(p2Created.GetControls()) != 1 {
		t.Fatalf("异服队友助战入场未收到控制快照: %+v", p2Created)
	}

	// 两名跨服队员各自操控本方角色普攻协同击杀怪物（120 HP，每人一击 80 伤害）。
	tree.Send(pid, &pb.BattleInputReq{
		UID:      1001,
		BattleId: battleID,
		UnitId:   p1Created.GetControls()[0].GetUnitId(),
		Sequence: 1,
		SkillId:  "1",
	})
	tree.Send(pid, &pb.BattleInputReq{
		UID:      2002,
		BattleId: battleID,
		UnitId:   p2Created.GetControls()[0].GetUnitId(),
		Sequence: 1,
		SkillId:  "1",
	})

	deadline = time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		_, ok1 := sink.finishedSnapshot(1001)
		_, ok2 := sink.finishedSnapshot(2002)
		if ok1 && ok2 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	f1, ok1 := sink.finishedSnapshot(1001)
	f2, ok2 := sink.finishedSnapshot(2002)
	if !ok1 || !ok2 || f1.GetOutcome() != pb.BattleOutcome_BATTLE_OUTCOME_ATTACKER_WIN ||
		f2.GetOutcome() != pb.BattleOutcome_BATTLE_OUTCOME_ATTACKER_WIN {
		t.Fatalf("双服参战队员未同时收到胜利终局通知: f1=%+v f2=%+v", f1, f2)
	}

	// 两名队员各自确认后 BattleActor 自动退出回收。
	tree.Send(pid, &pb.BattleResultConfirmedNtf{BattleId: battleID, Uid: 1001})
	tree.Send(pid, &pb.BattleResultConfirmedNtf{BattleId: battleID, Uid: 2002})
	deadline = time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if _, alive := tree.Lookup(def.BattleActorName(battleID)); !alive {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("全员确认结算后 BattleActor 未正常退出回收")
}
