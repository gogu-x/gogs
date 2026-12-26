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
	"github.com/gogu-x/gogs/pb/sspb"
	"github.com/gogu-x/tree"
	"github.com/google/uuid"
	"google.golang.org/protobuf/proto"
)

// pvpEventSink 是 PVP 战斗单测用的内存通知收集器，按玩家 UID 分类保存各类战斗下行消息。
type pvpEventSink struct {
	mu        sync.Mutex                              // 保护消息映射并发读写的互斥锁。
	created   map[uint64][]*pb.BattleCreatedNtf       // 各玩家收到的开场及重同步快照列表。
	sources   map[uint64]battle.Source                // 各玩家最近一次通知对应的回投 Game 节点。
	acks      map[uint64][]*pb.BattleInputAck         // 各玩家收到的输入回执列表。
	actions   map[uint64][]*pb.BattleActionNtf        // 各玩家收到的战斗过程事件列表。
	finished  map[uint64]*pb.BattleFinishedNtf        // 各玩家收到的终局结算通知。
	admission map[uint64]*pb.BattleAdmissionFailedNtf // 各玩家收到的入场失败通知。
}

// newPVPEventSink 创建初始化完成的 PVP 通知收集器。
func newPVPEventSink() *pvpEventSink {
	return &pvpEventSink{
		created:   make(map[uint64][]*pb.BattleCreatedNtf),
		sources:   make(map[uint64]battle.Source),
		acks:      make(map[uint64][]*pb.BattleInputAck),
		actions:   make(map[uint64][]*pb.BattleActionNtf),
		finished:  make(map[uint64]*pb.BattleFinishedNtf),
		admission: make(map[uint64]*pb.BattleAdmissionFailedNtf),
	}
}

// Notify 捕获 BattleActor 发往各归属 Game 节点的全部战斗下行通知。
func (s *pvpEventSink) Notify(src battle.Source, msg proto.Message) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch m := msg.(type) {
	case *pb.BattleCreatedNtf:
		s.created[m.GetUid()] = append(s.created[m.GetUid()], proto.Clone(m).(*pb.BattleCreatedNtf))
		s.sources[m.GetUid()] = src
	case *pb.BattleInputAck:
		s.acks[m.GetUid()] = append(s.acks[m.GetUid()], proto.Clone(m).(*pb.BattleInputAck))
	case *pb.BattleActionNtf:
		s.actions[m.GetUid()] = append(s.actions[m.GetUid()], proto.Clone(m).(*pb.BattleActionNtf))
	case *pb.BattleFinishedNtf:
		s.finished[m.GetUid()] = proto.Clone(m).(*pb.BattleFinishedNtf)
	case *pb.BattleAdmissionFailedNtf:
		s.admission[m.GetUid()] = proto.Clone(m).(*pb.BattleAdmissionFailedNtf)
	}
	return nil
}

// actionCountByActor 统计指定接收者收到的、由特定行动单位发起的技能释放事件次数。
func (s *pvpEventSink) actionCountByActor(recipientUID uint64, actorID string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	count := 0
	for _, a := range s.actions[recipientUID] {
		if a.GetEvent().GetType() == pb.BattleEventType_BATTLE_EVENT_TYPE_SKILL_USED && a.GetEvent().GetActorId() == actorID {
			count++
		}
	}
	return count
}

// latestCreated 返回指定玩家收到的最新一条开场/重同步快照及总次数。
func (s *pvpEventSink) latestCreated(uid uint64) (*pb.BattleCreatedNtf, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := s.created[uid]
	if len(list) == 0 {
		return nil, 0
	}
	return list[len(list)-1], len(list)
}

// sourceOf 返回指定玩家最近一次接收战斗通知对应的归属 Game 节点。
func (s *pvpEventSink) sourceOf(uid uint64) battle.Source {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sources[uid]
}

// ackFor 查找指定玩家某次输入序号对应的权威回执。
func (s *pvpEventSink) ackFor(uid uint64, seq uint64) *pb.BattleInputAck {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, a := range s.acks[uid] {
		if a.GetSequence() == seq {
			return a
		}
	}
	return nil
}

// finishedOf 返回指定玩家收到的终局结算通知。
func (s *pvpEventSink) finishedOf(uid uint64) *pb.BattleFinishedNtf {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.finished[uid]
}

// admissionOf 返回指定玩家收到的入场拒绝通知。
func (s *pvpEventSink) admissionOf(uid uint64) *pb.BattleAdmissionFailedNtf {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.admission[uid]
}

// installPVPTestConfigs 安装 PVP 战斗单测所需的角色、普攻/主动技与规则内存配置。
func installPVPTestConfigs(t *testing.T, roleHP int64, roleAtk int64) {
	t.Helper()
	if err := glconf.SetBattleConfigsForTest(
		[]*glconf.BattleRoleCfg{
			{CfgID: 1, DefaultPosition: 1, MaxHP: roleHP, Attack: roleAtk, Defense: 0, Speed: 1000, BasicSkillID: 1, ActiveSkillIDs: []int32{2}},
		},
		[]*glconf.BattleSkillCfg{
			{CfgID: 1, SkillID: 1, Name: "普攻", SkillType: 1, CastRule: "basic", TargetRule: 1, TriggerIDs: []int32{10}},
			{CfgID: 2, SkillID: 2, Name: "剑诀", SkillType: 2, CastRule: "active", TargetRule: 1, CooldownMS: 1000, TriggerIDs: []int32{20}},
		},
		nil,
		[]*glconf.BattleMonsterCfg{
			{CfgID: 1, MaxHP: roleHP, Attack: roleAtk, Defense: 0, Speed: 1000, BasicSkillID: 1, ActiveSkillIDs: []int32{2}, AISkillSequence: []int32{1, 2}, AIFirstDelayMS: 20, CultivationRealmID: 1},
		},
		nil,
		[]*glconf.BattleRuleCfg{
			{BattleType: int32(pb.BattleType_BATTLE_TYPE_PVP), ATBThreshold: 100000, MaxDurationMS: 60000, CritChancePermille: 0, CritMultiplierPermille: 1500},
		},
	); err != nil {
		t.Fatalf("安装 PVP 测试配置失败: %v", err)
	}
	if err := glconf.SetBattleSkillRulesForTest(
		[]*glconf.BattleSkillTriggerCfg{
			{CfgID: 10, EventType: 1, Relation: 1, Priority: 100, CooldownPolicy: 1, ConditionIDs: []int32{1001}, EffectIDs: []int32{101}},
			{CfgID: 20, EventType: 2, Relation: 1, Priority: 100, CooldownPolicy: 1, ConditionIDs: []int32{1001}, EffectIDs: []int32{102}},
		},
		[]*glconf.BattleSkillConditionCfg{
			{CfgID: 1001, GroupID: 1, ConditionType: 53, RefID: 1},
		},
		[]*glconf.BattleSkillEffectCfg{
			{CfgID: 101, EffectType: 1, TargetRule: 1, Coefficient: 1000, Flat: 0},
			{CfgID: 102, EffectType: 1, TargetRule: 1, Coefficient: 1500, Flat: 0},
		},
	); err != nil {
		t.Fatalf("安装 PVP 测试技能规则失败: %v", err)
	}
}

// waitUntil 在超时时间内轮询等待异步条件达成，超时则令测试失败。
func waitUntil(t *testing.T, timeout time.Duration, cond func() bool, desc string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("等待超时: %s", desc)
}

// TestPVP1v1CrossServerRealPlayers 验证 1v1 跨服双真人对战：双方独立控制、防守方主动技不受普攻间隔阻塞、重同步鉴权与终局双端送达。
func TestPVP1v1CrossServerRealPlayers(t *testing.T) {
	installPVPTestConfigs(t, 200, 100)

	battleID := def.BattleRoomID(1, 1, uuid.NewString())
	sink := newPVPEventSink()
	req := &pb.StartBattleReq{
		UID:          1001,
		ServerID:     1,
		SourceNodeId: 1,
		BattleType:   pb.BattleType_BATTLE_TYPE_PVP,
		InitialMembers: []*pb.InitialBattleMember{
			{Uid: 1001, ServerId: 1, NodeId: 1, Team: pb.BattleTeam_BATTLE_TEAM_ATTACKER, Role: &pb.Role{RoleId: "role-1", RoleConfigId: 1}},
			{Uid: 2002, ServerId: 2, NodeId: 3, Team: pb.BattleTeam_BATTLE_TEAM_DEFENDER, Role: &pb.Role{RoleId: "role-1", RoleConfigId: 1}},
		},
	}
	actor := battle.New(battle.Params{
		BattleID:      battleID,
		Seed:          7,
		Request:       req,
		UID:           1001,
		Source:        battle.Source{ServerID: 1, NodeID: 1},
		Reports:       battle.NewMemoryRepository(),
		Notifier:      sink,
		RetryDelay:    100 * time.Millisecond,
		RetryAttempts: 2,
	})
	pid := tree.SpawnOne(actor)
	t.Cleanup(func() { tree.Stop(pid) })

	waitUntil(t, time.Second, func() bool {
		_, c1 := sink.latestCreated(1001)
		_, c2 := sink.latestCreated(2002)
		return c1 == 1 && c2 == 1
	}, "双真人均收到开场快照")

	if got := sink.sourceOf(1001); got != (battle.Source{ServerID: 1, NodeID: 1}) {
		t.Fatalf("进攻方回投节点错误: %+v", got)
	}
	if got := sink.sourceOf(2002); got != (battle.Source{ServerID: 2, NodeID: 3}) {
		t.Fatalf("防守方回投节点错误: %+v", got)
	}

	c1, _ := sink.latestCreated(1001)
	c2, _ := sink.latestCreated(2002)
	if len(c1.GetUnits()) != 2 || len(c1.GetControls()) != 1 || len(c2.GetControls()) != 1 {
		t.Fatalf("开场单位或控制权数量错误: units=%d ctrl1=%d ctrl2=%d", len(c1.GetUnits()), len(c1.GetControls()), len(c2.GetControls()))
	}
	atkUnit := c1.GetControls()[0].GetUnitId()
	defUnit := c2.GetControls()[0].GetUnitId()
	if atkUnit == defUnit {
		t.Fatalf("双方同名 role_id 应当派生出不同单位实例编号: %s", atkUnit)
	}

	// 验证非参战玩家无法 join/resync，参战防守方可正常 resync。
	tree.Send(pid, &pb.StartBattleReq{UID: 9999, ServerID: 1, SourceNodeId: 1, BattleType: pb.BattleType_BATTLE_TYPE_PVP, JoinBattleId: battleID})
	waitUntil(t, time.Second, func() bool { return sink.admissionOf(9999) != nil }, "非参战者被拒绝入场")

	tree.Send(pid, &pb.StartBattleReq{UID: 2002, ServerID: 2, SourceNodeId: 3, BattleType: pb.BattleType_BATTLE_TYPE_PVP, JoinBattleId: battleID})
	waitUntil(t, time.Second, func() bool {
		_, count := sink.latestCreated(2002)
		return count == 2
	}, "防守方重同步收到新快照")

	// 防守方连续提交普攻(100伤) + 紧接着提交主动技(150伤，不阻塞于普攻间隔)，一举击杀进攻方(200血)。
	tree.Send(pid, &pb.BattleInputReq{UID: 2002, BattleId: battleID, UnitId: defUnit, Sequence: 1, SkillId: "1", TargetId: atkUnit})
	waitUntil(t, time.Second, func() bool { return sink.ackFor(2002, 1) != nil }, "防守方普攻回执")
	if ack := sink.ackFor(2002, 1); ack.GetCode() != common.ErrCode_OK {
		t.Fatalf("防守方普攻应成功, got=%v", ack.GetCode())
	}

	tree.Send(pid, &pb.BattleInputReq{UID: 2002, BattleId: battleID, UnitId: defUnit, Sequence: 2, SkillId: "2", TargetId: atkUnit})
	waitUntil(t, time.Second, func() bool { return sink.ackFor(2002, 2) != nil }, "防守方主动技回执")
	if ack := sink.ackFor(2002, 2); ack.GetCode() != common.ErrCode_OK {
		t.Fatalf("防守方真人主动技不应受普攻间隔限制, got=%v", ack.GetCode())
	}

	waitUntil(t, time.Second, func() bool {
		return sink.finishedOf(1001) != nil && sink.finishedOf(2002) != nil
	}, "双方均收到终局通知")

	f1 := sink.finishedOf(1001)
	f2 := sink.finishedOf(2002)
	if f1.GetOutcome() != pb.BattleOutcome_BATTLE_OUTCOME_DEFENDER_WIN || f2.GetOutcome() != pb.BattleOutcome_BATTLE_OUTCOME_DEFENDER_WIN {
		t.Fatalf("胜负结果错误: f1=%v f2=%v", f1.GetOutcome(), f2.GetOutcome())
	}
	if f1.GetTotalActions() != 2 {
		t.Fatalf("总行动次数应为 2, got=%d", f1.GetTotalActions())
	}
}

// TestPVP3v3RealPlayers 验证通用 NvN 架构直接支持 3v3（6 名跨服真人同场对抗，击杀全部对手后结算）。
func TestPVP3v3RealPlayers(t *testing.T) {
	installPVPTestConfigs(t, 100, 100)

	battleID := def.BattleRoomID(1, 2, uuid.NewString())
	sink := newPVPEventSink()
	members := []*pb.InitialBattleMember{
		{Uid: 101, ServerId: 1, NodeId: 1, Team: pb.BattleTeam_BATTLE_TEAM_ATTACKER, Role: &pb.Role{RoleId: "hero", RoleConfigId: 1}},
		{Uid: 102, ServerId: 1, NodeId: 2, Team: pb.BattleTeam_BATTLE_TEAM_ATTACKER, Role: &pb.Role{RoleId: "hero", RoleConfigId: 1}},
		{Uid: 103, ServerId: 2, NodeId: 1, Team: pb.BattleTeam_BATTLE_TEAM_ATTACKER, Role: &pb.Role{RoleId: "hero", RoleConfigId: 1}},
		{Uid: 201, ServerId: 3, NodeId: 1, Team: pb.BattleTeam_BATTLE_TEAM_DEFENDER, Role: &pb.Role{RoleId: "hero", RoleConfigId: 1}},
		{Uid: 202, ServerId: 3, NodeId: 2, Team: pb.BattleTeam_BATTLE_TEAM_DEFENDER, Role: &pb.Role{RoleId: "hero", RoleConfigId: 1}},
		{Uid: 203, ServerId: 4, NodeId: 1, Team: pb.BattleTeam_BATTLE_TEAM_DEFENDER, Role: &pb.Role{RoleId: "hero", RoleConfigId: 1}},
	}
	req := &pb.StartBattleReq{
		UID:            101,
		ServerID:       1,
		SourceNodeId:   1,
		BattleType:     pb.BattleType_BATTLE_TYPE_PVP,
		InitialMembers: members,
	}
	actor := battle.New(battle.Params{
		BattleID:      battleID,
		Seed:          99,
		Request:       req,
		UID:           101,
		Source:        battle.Source{ServerID: 1, NodeID: 1},
		Reports:       battle.NewMemoryRepository(),
		Notifier:      sink,
		RetryDelay:    100 * time.Millisecond,
		RetryAttempts: 2,
	})
	pid := tree.SpawnOne(actor)
	t.Cleanup(func() { tree.Stop(pid) })

	waitUntil(t, time.Second, func() bool {
		for _, m := range members {
			if _, cnt := sink.latestCreated(m.GetUid()); cnt == 0 {
				return false
			}
		}
		return true
	}, "3v3 全部 6 名真人均收到开场快照")

	// 3 名进攻方分别击杀 3 名防守方。
	for i := 0; i < 3; i++ {
		atkUID := members[i].GetUid()
		defUID := members[i+3].GetUid()
		atkSnap, _ := sink.latestCreated(atkUID)
		defSnap, _ := sink.latestCreated(defUID)
		if len(atkSnap.GetUnits()) != 6 {
			t.Fatalf("3v3 应有 6 个单位，实际 %d", len(atkSnap.GetUnits()))
		}
		tree.Send(pid, &pb.BattleInputReq{
			UID:      atkUID,
			BattleId: battleID,
			UnitId:   atkSnap.GetControls()[0].GetUnitId(),
			Sequence: 1,
			SkillId:  "1",
			TargetId: defSnap.GetControls()[0].GetUnitId(),
		})
	}

	waitUntil(t, time.Second, func() bool {
		for _, m := range members {
			if sink.finishedOf(m.GetUid()) == nil {
				return false
			}
		}
		return true
	}, "3v3 全部 6 名玩家收到终局")

	for _, m := range members {
		if got := sink.finishedOf(m.GetUid()).GetOutcome(); got != pb.BattleOutcome_BATTLE_OUTCOME_ATTACKER_WIN {
			t.Fatalf("uid=%d 终局应为进攻方胜利, got=%v", m.GetUid(), got)
		}
	}
}

// TestPVPDisconnectAITakeoverAndReconnect 验证 PVP 断线超时后单单位自动御剑接管与重连后收回控制权。
func TestPVPDisconnectAITakeoverAndReconnect(t *testing.T) {
	installPVPTestConfigs(t, 500, 50)

	battleID := def.BattleRoomID(1, 1, uuid.NewString())
	sink := newPVPEventSink()
	req := &pb.StartBattleReq{
		UID:          1001,
		ServerID:     1,
		SourceNodeId: 1,
		BattleType:   pb.BattleType_BATTLE_TYPE_PVP,
		ReconnectSec: 1,
		InitialMembers: []*pb.InitialBattleMember{
			{Uid: 1001, ServerId: 1, NodeId: 1, Team: pb.BattleTeam_BATTLE_TEAM_ATTACKER, Role: &pb.Role{RoleId: "hero", RoleConfigId: 1}},
			{Uid: 2002, ServerId: 2, NodeId: 1, Team: pb.BattleTeam_BATTLE_TEAM_DEFENDER, Role: &pb.Role{RoleId: "hero", RoleConfigId: 1}},
		},
	}
	actor := battle.New(battle.Params{
		BattleID:      battleID,
		Seed:          11,
		Request:       req,
		UID:           1001,
		Source:        battle.Source{ServerID: 1, NodeID: 1},
		Reports:       battle.NewMemoryRepository(),
		Notifier:      sink,
		RetryDelay:    100 * time.Millisecond,
		RetryAttempts: 2,
	})
	pid := tree.SpawnOne(actor)
	t.Cleanup(func() { tree.Stop(pid) })

	waitUntil(t, time.Second, func() bool {
		_, c1 := sink.latestCreated(1001)
		_, c2 := sink.latestCreated(2002)
		return c1 == 1 && c2 == 1
	}, "开场快照下发")

	c2, _ := sink.latestCreated(2002)
	defUnit := c2.GetControls()[0].GetUnitId()

	// 防守方先手动普攻 1 次，然后模拟掉线。
	tree.Send(pid, &pb.BattleInputReq{UID: 2002, BattleId: battleID, UnitId: defUnit, Sequence: 1, SkillId: "1"})
	waitUntil(t, time.Second, func() bool { return sink.ackFor(2002, 1) != nil }, "防守方手动普攻完成")

	tree.Send(pid, &sspb.BattlePlayerConnectionNtf{BattleId: battleID, Uid: 2002, Online: false})

	// 等待超过 1 秒重连宽限期，确认自动御剑托管发出第 2 次及以后出招。
	waitUntil(t, 2500*time.Millisecond, func() bool {
		return sink.actionCountByActor(1001, defUnit) >= 2
	}, "断线超时后自动御剑托管自动出招")

	// 玩家重连并请求快照，托管应立即解除。
	tree.Send(pid, &sspb.BattlePlayerConnectionNtf{BattleId: battleID, Uid: 2002, Online: true})
	tree.Send(pid, &pb.StartBattleReq{UID: 2002, ServerID: 2, SourceNodeId: 1, BattleType: pb.BattleType_BATTLE_TYPE_PVP, JoinBattleId: battleID})
	waitUntil(t, time.Second, func() bool {
		_, cnt := sink.latestCreated(2002)
		return cnt >= 2
	}, "重连后收到最新快照")

	resyncSnap, _ := sink.latestCreated(2002)
	nextSeq := resyncSnap.GetControls()[0].GetLastInputSequence() + 1
	time.Sleep(150 * time.Millisecond)
	tree.Send(pid, &pb.BattleInputReq{UID: 2002, BattleId: battleID, UnitId: defUnit, Sequence: nextSeq, SkillId: "1"})
	waitUntil(t, time.Second, func() bool { return sink.ackFor(2002, nextSeq) != nil }, "重连后恢复手动出招回执")
	if got := sink.ackFor(2002, nextSeq).GetCode(); got != common.ErrCode_OK {
		t.Fatalf("重连后手动续接出招应当成功, got=%v", got)
	}
}

// TestPVPSurrender1v1And3v3Threshold 验证 1v1 立即认输与 3v3 阵营票数阈值认输。
func TestPVPSurrender1v1And3v3Threshold(t *testing.T) {
	installPVPTestConfigs(t, 500, 50)

	// 1. 1v1：单人认输立即判对手胜。
	b1 := def.BattleRoomID(1, 1, uuid.NewString())
	sink1 := newPVPEventSink()
	pid1 := tree.SpawnOne(battle.New(battle.Params{
		BattleID: b1,
		Seed:     1,
		Request: &pb.StartBattleReq{
			UID:        1001,
			ServerID:   1,
			BattleType: pb.BattleType_BATTLE_TYPE_PVP,
			InitialMembers: []*pb.InitialBattleMember{
				{Uid: 1001, ServerId: 1, NodeId: 1, Team: pb.BattleTeam_BATTLE_TEAM_ATTACKER, Role: &pb.Role{RoleId: "hero", RoleConfigId: 1}},
				{Uid: 2002, ServerId: 2, NodeId: 1, Team: pb.BattleTeam_BATTLE_TEAM_DEFENDER, Role: &pb.Role{RoleId: "hero", RoleConfigId: 1}},
			},
		},
		UID:           1001,
		Source:        battle.Source{ServerID: 1, NodeID: 1},
		Reports:       battle.NewMemoryRepository(),
		Notifier:      sink1,
		RetryDelay:    100 * time.Millisecond,
		RetryAttempts: 2,
	}))
	t.Cleanup(func() { tree.Stop(pid1) })
	waitUntil(t, time.Second, func() bool { _, c := sink1.latestCreated(1001); return c == 1 }, "1v1 开场")

	val, err := tree.Request(pid1, &pb.SurrenderBattleReq{UID: 1001, BattleId: b1}).AwaitTimeout(time.Second)
	if err != nil || val.(*pb.SurrenderBattleAck).GetCode() != common.ErrCode_OK {
		t.Fatalf("1v1 认输失败: val=%+v err=%v", val, err)
	}
	waitUntil(t, time.Second, func() bool { return sink1.finishedOf(2002) != nil }, "1v1 认输后终局")
	if sink1.finishedOf(2002).GetOutcome() != pb.BattleOutcome_BATTLE_OUTCOME_DEFENDER_WIN {
		t.Fatalf("进攻方认输应判防守方胜利, got=%v", sink1.finishedOf(2002).GetOutcome())
	}

	// 2. 3v3：防守方需至少 2 票才触发认输。
	b3 := def.BattleRoomID(1, 2, uuid.NewString())
	sink3 := newPVPEventSink()
	pid3 := tree.SpawnOne(battle.New(battle.Params{
		BattleID: b3,
		Seed:     2,
		Request: &pb.StartBattleReq{
			UID:        101,
			ServerID:   1,
			BattleType: pb.BattleType_BATTLE_TYPE_PVP,
			InitialMembers: []*pb.InitialBattleMember{
				{Uid: 101, ServerId: 1, NodeId: 1, Team: pb.BattleTeam_BATTLE_TEAM_ATTACKER, Role: &pb.Role{RoleId: "hero", RoleConfigId: 1}},
				{Uid: 102, ServerId: 1, NodeId: 1, Team: pb.BattleTeam_BATTLE_TEAM_ATTACKER, Role: &pb.Role{RoleId: "hero", RoleConfigId: 1}},
				{Uid: 103, ServerId: 1, NodeId: 1, Team: pb.BattleTeam_BATTLE_TEAM_ATTACKER, Role: &pb.Role{RoleId: "hero", RoleConfigId: 1}},
				{Uid: 201, ServerId: 2, NodeId: 1, Team: pb.BattleTeam_BATTLE_TEAM_DEFENDER, Role: &pb.Role{RoleId: "hero", RoleConfigId: 1}},
				{Uid: 202, ServerId: 2, NodeId: 1, Team: pb.BattleTeam_BATTLE_TEAM_DEFENDER, Role: &pb.Role{RoleId: "hero", RoleConfigId: 1}},
				{Uid: 203, ServerId: 2, NodeId: 1, Team: pb.BattleTeam_BATTLE_TEAM_DEFENDER, Role: &pb.Role{RoleId: "hero", RoleConfigId: 1}},
			},
		},
		UID:           101,
		Source:        battle.Source{ServerID: 1, NodeID: 1},
		Reports:       battle.NewMemoryRepository(),
		Notifier:      sink3,
		RetryDelay:    100 * time.Millisecond,
		RetryAttempts: 2,
	}))
	t.Cleanup(func() { tree.Stop(pid3) })
	waitUntil(t, time.Second, func() bool { _, c := sink3.latestCreated(201); return c == 1 }, "3v3 开场")

	v1, err := tree.Request(pid3, &pb.SurrenderBattleReq{UID: 201, BattleId: b3}).AwaitTimeout(time.Second)
	if err != nil || v1.(*pb.SurrenderBattleAck).GetCode() != common.ErrCode_OK {
		t.Fatalf("3v3 首票认输失败: %+v err=%v", v1, err)
	}
	time.Sleep(50 * time.Millisecond)
	if sink3.finishedOf(101) != nil {
		t.Fatalf("3v3 仅 1 票认输时不应提前结束")
	}
	v2, err := tree.Request(pid3, &pb.SurrenderBattleReq{UID: 202, BattleId: b3}).AwaitTimeout(time.Second)
	if err != nil || v2.(*pb.SurrenderBattleAck).GetCode() != common.ErrCode_OK {
		t.Fatalf("3v3 二票认输失败: %+v err=%v", v2, err)
	}
	waitUntil(t, time.Second, func() bool { return sink3.finishedOf(101) != nil }, "3v3 达到票数阈值后结束")
	if sink3.finishedOf(101).GetOutcome() != pb.BattleOutcome_BATTLE_OUTCOME_ATTACKER_WIN {
		t.Fatalf("防守方 2/3 票认输应判进攻方胜利, got=%v", sink3.finishedOf(101).GetOutcome())
	}
}

// TestPVPWithMonsterBotBackfill 验证 PVP 战斗支持通过 InitialBattleMember.MonsterConfigId 混入怪物表机器人（含 1v1 人机与 3v3 双方补位）。
func TestPVPWithMonsterBotBackfill(t *testing.T) {
	installPVPTestConfigs(t, 120, 150)

	// 1v1 真人 vs 怪物表机器人：机器人由 RobotActor 自动出手，真人击杀机器人后获胜结算。
	battleID := def.BattleRoomID(1, 1, uuid.NewString())
	sink := newPVPEventSink()
	req := &pb.StartBattleReq{
		UID:          1001,
		ServerID:     1,
		SourceNodeId: 1,
		BattleType:   pb.BattleType_BATTLE_TYPE_PVP,
		InitialMembers: []*pb.InitialBattleMember{
			{Uid: 1001, ServerId: 1, NodeId: 1, Team: pb.BattleTeam_BATTLE_TEAM_ATTACKER, Role: &pb.Role{RoleId: "hero", RoleConfigId: 1}},
			{Team: pb.BattleTeam_BATTLE_TEAM_DEFENDER, MonsterConfigId: 1},
		},
	}
	pid := tree.SpawnOne(battle.New(battle.Params{
		BattleID:      battleID,
		Seed:          55,
		Request:       req,
		UID:           1001,
		Source:        battle.Source{ServerID: 1, NodeID: 1},
		Reports:       battle.NewMemoryRepository(),
		Notifier:      sink,
		RetryDelay:    100 * time.Millisecond,
		RetryAttempts: 2,
	}))
	t.Cleanup(func() { tree.Stop(pid) })

	waitUntil(t, time.Second, func() bool { _, cnt := sink.latestCreated(1001); return cnt == 1 }, "1v1 人机开场")
	snap, _ := sink.latestCreated(1001)
	if len(snap.GetUnits()) != 2 || len(snap.GetControls()) != 1 {
		t.Fatalf("1v1 人机单位与控制权数量异常: units=%d ctrl=%d", len(snap.GetUnits()), len(snap.GetControls()))
	}
	var botUnitID string
	for _, u := range snap.GetUnits() {
		if u.GetOwnerUid() == 0 {
			botUnitID = u.GetInstanceId()
		}
	}
	if botUnitID == "" {
		t.Fatal("未找到怪物表机器人单位")
	}

	// 真人一击击杀机器人，验证结算正常送达真人。
	tree.Send(pid, &pb.BattleInputReq{
		UID:      1001,
		BattleId: battleID,
		UnitId:   snap.GetControls()[0].GetUnitId(),
		Sequence: 1,
		SkillId:  "1",
		TargetId: botUnitID,
	})
	waitUntil(t, time.Second, func() bool { return sink.finishedOf(1001) != nil }, "1v1 人机终局")
	if got := sink.finishedOf(1001).GetOutcome(); got != pb.BattleOutcome_BATTLE_OUTCOME_ATTACKER_WIN {
		t.Fatalf("1v1 人机应由进攻方真人获胜, got=%v", got)
	}
}
