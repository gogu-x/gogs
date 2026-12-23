package multirealm_test

import (
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/gogu-x/gogs/cross/kit"
	"github.com/gogu-x/gogs/cross/multirealm"
	"github.com/gogu-x/gogs/def"
	gameevent "github.com/gogu-x/gogs/game/event"
	"github.com/gogu-x/gogs/glconf"
	_ "github.com/gogu-x/gogs/pb"
	"github.com/gogu-x/gogs/pb/cspb/pb_battle"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
	"github.com/gogu-x/gogs/pb/cspb/pb_multirealm"
	"github.com/gogu-x/gogs/pb/cspb/pb_room"
	"github.com/gogu-x/gogs/pb/sspb"
	"github.com/gogu-x/tree"
	"github.com/gogu-x/tree/codec"
	"google.golang.org/protobuf/proto"
)

type pushRecord struct {
	source kit.Source
	uids   []uint64
	msg    proto.Message
}

type captureNotifier struct {
	mu      sync.Mutex
	records []pushRecord
}

// PushBatch 记录每次跨服广播的目标节点、玩家列表与解码后的协议消息。
func (c *captureNotifier) PushBatch(source kit.Source, uids []uint64, payload []byte) error {
	decoded, err := codec.ProtoCodec.Unmarshal(payload)
	if err != nil {
		return err
	}
	pm, _ := decoded.(proto.Message)
	c.mu.Lock()
	defer c.mu.Unlock()
	c.records = append(c.records, pushRecord{
		source: source,
		uids:   slices.Clone(uids),
		msg:    pm,
	})
	return nil
}

// countMultiRealmNtfs 统计已广播的多人秘境状态通知批次数。
func (c *captureNotifier) countMultiRealmNtfs() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	count := 0
	for _, r := range c.records {
		if _, ok := r.msg.(*pb_multirealm.MultiRealmStateNtf); ok {
			count++
		}
	}
	return count
}

// testProfile 构造指定归属区服玩家的权威跨服入房档案。
func testProfile(uid uint64, serverID, nodeID uint32, name string) *sspb.CrossMemberProfile {
	return &sspb.CrossMemberProfile{
		Endpoint: &sspb.CrossPlayerEndpoint{Uid: uid, ServerId: serverID, NodeId: nodeID},
		Name:     name,
		Role:     &pb_battle.Role{RoleId: "hero-1", RoleConfigId: 1},
	}
}

// TestSoloAndTeamShareMultiRealmOnCross 验证单人直开（AutoStart）与多人组队在同一套跨服玩法与底层房间上的一致流程。
func TestSoloAndTeamShareMultiRealmOnCross(t *testing.T) {
	installMultiRealmConfigsForTest(t)
	notifier := &captureNotifier{}
	mgrPID := tree.SpawnOne(multirealm.NewWithOptions(multirealm.Options{
		ServerID:    1,
		NodeID:      2,
		Notifier:    notifier,
		IdleTimeout: 5 * time.Second,
	}))
	t.Cleanup(func() {
		if _, ok := tree.Lookup(def.CrossMultiRealm); ok {
			tree.Stop(mgrPID)
		}
	})

	if _, err := tree.Request(mgrPID, gameevent.NewServerOpened()).AwaitTimeout(time.Second); err != nil {
		t.Fatalf("开服事件处理失败: %v", err)
	}

	// ---------------- 1. 单人模式（ROOM_MODE_SOLO）：选关卡即自动开局进图 ----------------
	soloVal, err := tree.Request(mgrPID, &sspb.CrossEnterMultiRealmReq{
		Creator: testProfile(1001, 1, 1, "SoloPlayer"),
		RealmId: "bamboo",
		Mode:    pb_room.RoomMode_ROOM_MODE_SOLO,
	}).AwaitTimeout(time.Second)
	if err != nil {
		t.Fatalf("单人进入秘境失败: %v", err)
	}
	soloAck := soloVal.(*sspb.CrossEnterMultiRealmAck)
	if soloAck.GetCode() != pb_common.ErrCode_OK ||
		soloAck.GetRoom().GetPhase() != pb_room.RoomPhase_ROOM_PHASE_PLAYING ||
		soloAck.GetRoom().GetMaxMembers() != 1 {
		t.Fatalf("单人进入秘境未直接进入 PLAYING 态: %+v", soloAck)
	}
	soloRoomID := soloAck.GetRoom().GetRoomId()
	soloRoomPID, exists := tree.Lookup(def.CrossRoomActorName(soloRoomID))
	if !exists {
		t.Fatalf("单人房间 Actor 未注册: %s", soloRoomID)
	}

	// 单人房间无需手动发 StartRoomReq，直接查询局内秘境状态即可成功。
	soloStateVal, err := tree.Request(soloRoomPID, &sspb.CrossGetMultiRealmStateReq{
		RoomId:   soloRoomID,
		Operator: &sspb.CrossPlayerEndpoint{Uid: 1001, ServerId: 1, NodeId: 1},
	}).AwaitTimeout(time.Second)
	if err != nil || soloStateVal.(*sspb.CrossGetMultiRealmStateAck).GetCode() != pb_common.ErrCode_OK {
		t.Fatalf("单人自动开局后查询秘境状态失败: err=%v val=%+v", err, soloStateVal)
	}

	// 他人尝试加入单人进行中房间必须被拒绝。
	soloJoinVal, err := tree.Request(soloRoomPID, &sspb.CrossJoinRoomReq{
		RoomId:  soloRoomID,
		PlayKey: def.PlayKeyMultiRealm,
		Member:  testProfile(2002, 2, 1, "Intruder"),
	}).AwaitTimeout(time.Second)
	if err != nil || soloJoinVal.(*sspb.CrossJoinRoomAck).GetCode() == pb_common.ErrCode_OK {
		t.Fatalf("单人房间不应允许其他玩家加入: %+v", soloJoinVal)
	}

	// 单人退出房间即自动销毁。
	if _, err := tree.Request(soloRoomPID, &sspb.CrossLeaveRoomReq{
		RoomId:   soloRoomID,
		Operator: &sspb.CrossPlayerEndpoint{Uid: 1001, ServerId: 1, NodeId: 1},
	}).AwaitTimeout(time.Second); err != nil {
		t.Fatalf("单人离开秘境失败: %v", err)
	}

	// ---------------- 2. 组队模式（ROOM_MODE_TEAM）：WAITING 准备 -> 队长 Start -> PLAYING ----------------
	teamVal, err := tree.Request(mgrPID, &sspb.CrossEnterMultiRealmReq{
		Creator:    testProfile(1001, 1, 1, "Alice"),
		RealmId:    "bamboo",
		Mode:       pb_room.RoomMode_ROOM_MODE_TEAM,
		MaxMembers: 2,
	}).AwaitTimeout(time.Second)
	if err != nil {
		t.Fatalf("组队进入秘境建房失败: %v", err)
	}
	teamAck := teamVal.(*sspb.CrossEnterMultiRealmAck)
	if teamAck.GetCode() != pb_common.ErrCode_OK || teamAck.GetRoom().GetPhase() != pb_room.RoomPhase_ROOM_PHASE_WAITING {
		t.Fatalf("组队建房初始状态异常: %+v", teamAck)
	}
	teamRoomID := teamAck.GetRoom().GetRoomId()
	teamRoomPID, _ := tree.Lookup(def.CrossRoomActorName(teamRoomID))

	// 玩法标识不匹配的进房请求必须被底层房间拒绝，防止串玩法进房。
	wrongPlayVal, err := tree.Request(teamRoomPID, &sspb.CrossJoinRoomReq{
		RoomId:  teamRoomID,
		PlayKey: "other_play",
		Member:  testProfile(2002, 2, 1, "Bob"),
	}).AwaitTimeout(time.Second)
	if err != nil || wrongPlayVal.(*sspb.CrossJoinRoomAck).GetCode() != pb_common.ErrCode_INVALID_CROSS_REQUEST {
		t.Fatalf("错误玩法标识的进房请求未被拦截: %+v", wrongPlayVal)
	}

	// 2 服玩家 Bob 经多人秘境入口加入队伍。
	joinVal, err := tree.Request(teamRoomPID, &sspb.CrossJoinRoomReq{
		RoomId:  teamRoomID,
		PlayKey: def.PlayKeyMultiRealm,
		Member:  testProfile(2002, 2, 1, "Bob"),
	}).AwaitTimeout(time.Second)
	if err != nil || joinVal.(*sspb.CrossJoinRoomAck).GetCode() != pb_common.ErrCode_OK {
		t.Fatalf("异服队友加入队伍失败: err=%v val=%+v", err, joinVal)
	}

	// Bob 准备 -> 队长 Alice 开局 -> 触发同一个 OnStart 广播秘境状态。
	if _, err := tree.Request(teamRoomPID, &sspb.CrossSetRoomReadyReq{
		RoomId:   teamRoomID,
		Operator: &sspb.CrossPlayerEndpoint{Uid: 2002, ServerId: 2, NodeId: 1},
		Ready:    true,
	}).AwaitTimeout(time.Second); err != nil {
		t.Fatalf("队员准备失败: %v", err)
	}

	ntfsBefore := notifier.countMultiRealmNtfs()
	startVal, err := tree.Request(teamRoomPID, &sspb.CrossStartRoomReq{
		RoomId:   teamRoomID,
		Operator: &sspb.CrossPlayerEndpoint{Uid: 1001, ServerId: 1, NodeId: 1},
	}).AwaitTimeout(time.Second)
	if err != nil || startVal.(*sspb.CrossStartRoomAck).GetCode() != pb_common.ErrCode_OK {
		t.Fatalf("队长开局失败: err=%v val=%+v", err, startVal)
	}
	if notifier.countMultiRealmNtfs()-ntfsBefore != 2 {
		t.Fatalf("组队开局应向 1 服和 2 服各广播 1 批 MultiRealmStateNtf")
	}

	// 验证停服摘流等待该房间收尾。
	closingDone := make(chan error, 1)
	go func() {
		_, err := tree.Request(mgrPID, gameevent.NewServerClosing()).AwaitTimeout(2 * time.Second)
		closingDone <- err
	}()
	time.Sleep(30 * time.Millisecond)

	_, _ = tree.Request(teamRoomPID, &sspb.CrossLeaveRoomReq{
		RoomId:   teamRoomID,
		Operator: &sspb.CrossPlayerEndpoint{Uid: 1001, ServerId: 1, NodeId: 1},
	}).AwaitTimeout(time.Second)
	_, _ = tree.Request(teamRoomPID, &sspb.CrossLeaveRoomReq{
		RoomId:   teamRoomID,
		Operator: &sspb.CrossPlayerEndpoint{Uid: 2002, ServerId: 2, NodeId: 1},
	}).AwaitTimeout(time.Second)

	if err := <-closingDone; err != nil {
		t.Fatalf("存量房间清空后停服摘流未完成: %v", err)
	}
}

// TestGameplaySingleServerJoinPolicy 验证玩法通过 ValidateJoin 钩子即可自主限制单服组队，无需改动底层 cross/room。
func TestGameplaySingleServerJoinPolicy(t *testing.T) {
	installMultiRealmConfigsForTest(t)
	mgrPID := tree.SpawnOne(multirealm.NewWithOptions(multirealm.Options{
		ServerID:         1,
		NodeID:           1,
		Notifier:         &captureNotifier{},
		IdleTimeout:      5 * time.Second,
		SingleServerOnly: true,
	}))
	t.Cleanup(func() {
		if _, ok := tree.Lookup(def.CrossMultiRealm); ok {
			tree.Stop(mgrPID)
		}
	})
	_, _ = tree.Request(mgrPID, gameevent.NewServerOpened()).AwaitTimeout(time.Second)

	createVal, err := tree.Request(mgrPID, &sspb.CrossEnterMultiRealmReq{
		Creator: testProfile(1001, 1, 1, "Server1Leader"),
		RealmId: "bamboo",
		Mode:    pb_room.RoomMode_ROOM_MODE_TEAM,
	}).AwaitTimeout(time.Second)
	if err != nil {
		t.Fatalf("建队失败: %v", err)
	}
	roomID := createVal.(*sspb.CrossEnterMultiRealmAck).GetRoom().GetRoomId()
	roomPID, _ := tree.Lookup(def.CrossRoomActorName(roomID))

	crossJoinVal, err := tree.Request(roomPID, &sspb.CrossJoinRoomReq{
		RoomId:  roomID,
		PlayKey: def.PlayKeyMultiRealm,
		Member:  testProfile(2002, 2, 1, "Server2Player"),
	}).AwaitTimeout(time.Second)
	if err != nil || crossJoinVal.(*sspb.CrossJoinRoomAck).GetCode() != pb_common.ErrCode_INVALID_CROSS_REQUEST {
		t.Fatalf("单服限定策略未能拦截异服玩家: err=%v val=%+v", err, crossJoinVal)
	}

	sameServerVal, err := tree.Request(roomPID, &sspb.CrossJoinRoomReq{
		RoomId:  roomID,
		PlayKey: def.PlayKeyMultiRealm,
		Member:  testProfile(1002, 1, 2, "Server1Teammate"),
	}).AwaitTimeout(time.Second)
	if err != nil || sameServerVal.(*sspb.CrossJoinRoomAck).GetCode() != pb_common.ErrCode_OK {
		t.Fatalf("同服玩家加入失败: err=%v val=%+v", err, sameServerVal)
	}
}

// installMultiRealmConfigsForTest 安装带起始怪、隐藏首领与隐藏秘藏的内存秘境地图配置，并在测试结束时清空。
func installMultiRealmConfigsForTest(t *testing.T) {
	t.Helper()
	err := glconf.SetBattleConfigsForTest(
		nil,
		nil,
		nil,
		[]*glconf.BattleMonsterCfg{
			{CfgID: 7, MaxHP: 100, Attack: 10, Defense: 2, Speed: 100, BasicSkillID: 1},
			{CfgID: 21, MaxHP: 300, Attack: 25, Defense: 5, Speed: 100, BasicSkillID: 1},
		},
		[]*glconf.BattleMonsterGroupCfg{
			{CfgID: 7, Members: []*pb_common.TypIDVal{{Typ: "battle_monster", Id: 7, Val: 1}}},
			{CfgID: 21, Members: []*pb_common.TypIDVal{{Typ: "battle_monster", Id: 21, Val: 1}}},
		},
		nil,
	)
	if err != nil {
		t.Fatalf("安装测试怪物配置失败: %v", err)
	}
	if err := glconf.SetRealmMapCfgForTest([]*glconf.RealmMapCfg{
		{
			CfgID:         1,
			RealmID:       "bamboo",
			LayoutID:      1,
			CenterX:       512,
			CenterY:       512,
			InitialRadius: 180,
			RevealRadius:  200,
			ChestRadius:   150,
			MinRealmID:    0,
		},
	}); err != nil {
		t.Fatalf("安装测试秘境入口配置失败: %v", err)
	}
	if err := glconf.SetRealmPointCfgForTest([]*glconf.RealmPointCfg{
		{CfgID: 1001, LayoutID: 1, PointID: 1, X: 400, Y: 512, Kind: "monster", MonsterGroupID: 7, RewardID: 5018, Count: 1, Name: "竹林地精"},
		{CfgID: 1026, LayoutID: 1, PointID: 26, X: 260, Y: 512, Kind: "boss", MonsterGroupID: 21, RewardID: 5020, Count: 1, Name: "镇渊古兽"},
		{CfgID: 1101, LayoutID: 1, PointID: 101, X: 310, Y: 512, Kind: "chest", MonsterGroupID: 0, RewardID: 2001, Count: 80, Name: "古修秘藏"},
	}); err != nil {
		t.Fatalf("安装测试秘境点位配置失败: %v", err)
	}
	t.Cleanup(func() {
		_ = glconf.SetRealmMapCfgForTest(nil)
		_ = glconf.SetRealmPointCfgForTest(nil)
	})
}

// TestMultiRealmMapFogConcurrentEngageCoopSettleAndChest 验证房间码招募、迷雾揭开、并发开战预占唤醒、战败解锁、协同结算发奖与开箱完整闭环。
func TestMultiRealmMapFogConcurrentEngageCoopSettleAndChest(t *testing.T) {
	installMultiRealmConfigsForTest(t)

	notifier := &captureNotifier{}
	mgrPID := tree.SpawnOne(multirealm.NewWithOptions(multirealm.Options{
		ServerID:    1,
		NodeID:      1,
		Notifier:    notifier,
		IdleTimeout: 5 * time.Second,
	}))
	t.Cleanup(func() {
		if _, ok := tree.Lookup(def.CrossMultiRealm); ok {
			tree.Stop(mgrPID)
		}
	})
	_, _ = tree.Request(mgrPID, gameevent.NewServerOpened()).AwaitTimeout(time.Second)

	// 1. Alice 建队：分配 6 位短房间码并出现在公开招募列表中。
	enterVal, err := tree.Request(mgrPID, &sspb.CrossEnterMultiRealmReq{
		Creator:    testProfile(1001, 1, 1, "Alice"),
		RealmId:    "bamboo",
		Mode:       pb_room.RoomMode_ROOM_MODE_TEAM,
		MaxMembers: 3,
	}).AwaitTimeout(time.Second)
	if err != nil {
		t.Fatalf("创建多人秘境队伍失败: %v", err)
	}
	roomSnap := enterVal.(*sspb.CrossEnterMultiRealmAck).GetRoom()
	roomID := roomSnap.GetRoomId()
	roomCode := roomSnap.GetRoomCode()
	if len(roomCode) != 6 || !roomSnap.GetPublicRecruit() {
		t.Fatalf("未生成合法 6 位房间码或默认公开招募状态: %+v", roomSnap)
	}

	listVal, err := tree.Request(mgrPID, &sspb.CrossListMultiRealmRoomsReq{RealmId: "bamboo"}).AwaitTimeout(time.Second)
	if err != nil || len(listVal.(*sspb.CrossListMultiRealmRoomsAck).GetRooms()) != 1 {
		t.Fatalf("公开招募列表未查到新建房间: err=%v val=%+v", err, listVal)
	}

	// 2. 异服玩家 Bob 通过 6 位短房间码加入队伍并准备就绪，队长开局。
	joinCodeVal, err := tree.Request(mgrPID, &sspb.CrossJoinMultiRealmByCodeReq{
		RoomCode: roomCode,
		Member:   testProfile(2002, 2, 1, "Bob"),
	}).AwaitTimeout(time.Second)
	if err != nil || joinCodeVal.(*sspb.CrossJoinMultiRealmByCodeAck).GetCode() != pb_common.ErrCode_OK {
		t.Fatalf("通过 6 位房间码进队失败: err=%v val=%+v", err, joinCodeVal)
	}

	roomPID, _ := tree.Lookup(def.CrossRoomActorName(roomID))
	aliceEP := &sspb.CrossPlayerEndpoint{Uid: 1001, ServerId: 1, NodeId: 1}
	bobEP := &sspb.CrossPlayerEndpoint{Uid: 2002, ServerId: 2, NodeId: 1}

	_, _ = tree.Request(roomPID, &sspb.CrossSetRoomReadyReq{RoomId: roomID, Operator: bobEP, Ready: true}).AwaitTimeout(time.Second)
	startVal, err := tree.Request(roomPID, &sspb.CrossStartRoomReq{RoomId: roomID, Operator: aliceEP}).AwaitTimeout(time.Second)
	if err != nil || startVal.(*sspb.CrossStartRoomAck).GetCode() != pb_common.ErrCode_OK {
		t.Fatalf("组队开局失败: err=%v val=%+v", err, startVal)
	}

	// 3. 初始迷雾校验：仅 1 号起始怪可见，26 号隐藏首领与 101 号秘藏宝箱均隐藏不下发。
	stateVal, _ := tree.Request(roomPID, &sspb.CrossGetMultiRealmStateReq{RoomId: roomID, Operator: aliceEP}).AwaitTimeout(time.Second)
	initState := stateVal.(*sspb.CrossGetMultiRealmStateAck).GetState()
	if initState.GetTotalMonsters() != 2 || initState.GetClearedMonsters() != 0 || len(initState.GetPoints()) != 1 ||
		initState.GetPoints()[0].GetPointId() != 1 {
		t.Fatalf("起始迷雾视野点位不符合预期: %+v", initState)
	}

	// 4. 并发点选同一怪物：Alice 获得 CREATE，Bob 在绑定窗口内发起请求自动排队，绑定后唤醒为 JOIN。
	engage1Val, err := tree.Request(roomPID, &sspb.CrossEngageMultiRealmPointReq{
		RoomId:   roomID,
		PointId:  1,
		Operator: aliceEP,
	}).AwaitTimeout(time.Second)
	if err != nil {
		t.Fatalf("Alice 预占怪物点失败: %v", err)
	}
	engage1 := engage1Val.(*sspb.CrossEngageMultiRealmPointAck)
	if engage1.GetCode() != pb_common.ErrCode_OK ||
		engage1.GetAction() != sspb.CrossMultiRealmBattleAction_CROSS_MULTI_REALM_BATTLE_ACTION_CREATE ||
		engage1.GetMonsterGroupId() != 7 {
		t.Fatalf("Alice 预占响应异常: %+v", engage1)
	}

	bobJoinFuture := tree.Request(roomPID, &sspb.CrossEngageMultiRealmPointReq{
		RoomId:   roomID,
		PointId:  1,
		Operator: bobEP,
	})
	battle1ID := "1:1:550e8400-e29b-41d4-a716-446655440001"
	bindVal, err := tree.Request(roomPID, &sspb.CrossBindMultiRealmBattleReq{
		RoomId:   roomID,
		PointId:  1,
		BattleId: battle1ID,
		Operator: aliceEP,
	}).AwaitTimeout(time.Second)
	if err != nil || bindVal.(*sspb.CrossBindMultiRealmBattleAck).GetCode() != pb_common.ErrCode_OK {
		t.Fatalf("绑定战斗编号失败: err=%v val=%+v", err, bindVal)
	}

	bobEngageVal, err := bobJoinFuture.AwaitTimeout(time.Second)
	if err != nil {
		t.Fatalf("Bob 并发助战等待超时: %v", err)
	}
	bobEngage := bobEngageVal.(*sspb.CrossEngageMultiRealmPointAck)
	if bobEngage.GetCode() != pb_common.ErrCode_OK ||
		bobEngage.GetAction() != sspb.CrossMultiRealmBattleAction_CROSS_MULTI_REALM_BATTLE_ACTION_JOIN ||
		bobEngage.GetActiveBattleId() != battle1ID {
		t.Fatalf("Bob 未被自动唤醒加入同一场战斗: %+v", bobEngage)
	}

	// 5. 战败释放点位锁，允许队伍重新发起挑战。
	defeatVal, err := tree.Request(roomPID, &sspb.CrossSettleMultiRealmBattleReq{
		RoomId:   roomID,
		PointId:  1,
		BattleId: battle1ID,
		Outcome:  pb_battle.BattleOutcome_BATTLE_OUTCOME_DEFENDER_WIN,
		Operator: aliceEP,
	}).AwaitTimeout(time.Second)
	if err != nil || defeatVal.(*sspb.CrossSettleMultiRealmBattleAck).GetGrantReward() {
		t.Fatalf("战败结算结果异常: err=%v val=%+v", err, defeatVal)
	}
	if defeatVal.(*sspb.CrossSettleMultiRealmBattleAck).GetState().GetPoints()[0].GetStatus() !=
		pb_multirealm.MultiRealmPointStatus_MULTI_REALM_POINT_STATUS_VISIBLE {
		t.Fatalf("战败后点位未恢复为可挑战 VISIBLE 状态")
	}

	// 6. 重新挑战并协同获胜：揭开周围首领与宝箱迷雾，同场两名参战者各获一次发奖授权。
	_, _ = tree.Request(roomPID, &sspb.CrossEngageMultiRealmPointReq{RoomId: roomID, PointId: 1, Operator: aliceEP}).AwaitTimeout(time.Second)
	battle2ID := "1:1:550e8400-e29b-41d4-a716-446655440002"
	_, _ = tree.Request(roomPID, &sspb.CrossBindMultiRealmBattleReq{RoomId: roomID, PointId: 1, BattleId: battle2ID, Operator: aliceEP}).AwaitTimeout(time.Second)
	_, _ = tree.Request(roomPID, &sspb.CrossEngageMultiRealmPointReq{RoomId: roomID, PointId: 1, Operator: bobEP}).AwaitTimeout(time.Second)

	aliceWinVal, err := tree.Request(roomPID, &sspb.CrossSettleMultiRealmBattleReq{
		RoomId:   roomID,
		PointId:  1,
		BattleId: battle2ID,
		Outcome:  pb_battle.BattleOutcome_BATTLE_OUTCOME_ATTACKER_WIN,
		Operator: aliceEP,
	}).AwaitTimeout(time.Second)
	if err != nil {
		t.Fatalf("Alice 胜利结算失败: %v", err)
	}
	aliceWin := aliceWinVal.(*sspb.CrossSettleMultiRealmBattleAck)
	if !aliceWin.GetGrantReward() || aliceWin.GetRewardId() != 5018 || aliceWin.GetState().GetClearedMonsters() != 1 {
		t.Fatalf("Alice 胜利未授权发奖或未推进击杀数: %+v", aliceWin)
	}
	if len(aliceWin.GetState().GetPoints()) != 3 {
		t.Fatalf("击败 1 号点后应揭开 26 号首领与 101 号秘藏，实际可见点数=%d", len(aliceWin.GetState().GetPoints()))
	}

	bobWinVal, _ := tree.Request(roomPID, &sspb.CrossSettleMultiRealmBattleReq{
		RoomId:   roomID,
		PointId:  1,
		BattleId: battle2ID,
		Outcome:  pb_battle.BattleOutcome_BATTLE_OUTCOME_ATTACKER_WIN,
		Operator: bobEP,
	}).AwaitTimeout(time.Second)
	if !bobWinVal.(*sspb.CrossSettleMultiRealmBattleAck).GetGrantReward() {
		t.Fatalf("同场助战获胜队员 Bob 应同样获得本场奖励授权")
	}
	dupWinVal, _ := tree.Request(roomPID, &sspb.CrossSettleMultiRealmBattleReq{
		RoomId:   roomID,
		PointId:  1,
		BattleId: battle2ID,
		Outcome:  pb_battle.BattleOutcome_BATTLE_OUTCOME_ATTACKER_WIN,
		Operator: bobEP,
	}).AwaitTimeout(time.Second)
	if dupWinVal.(*sspb.CrossSettleMultiRealmBattleAck).GetGrantReward() {
		t.Fatalf("同一队员重复上报胜利不得重复发奖")
	}

	// 7. 开启已揭雾的 101 号秘藏宝箱：首次成功并从可见点移除，重复开启被拒绝。
	chestVal, err := tree.Request(roomPID, &sspb.CrossClaimMultiRealmChestReq{
		RoomId:   roomID,
		PointId:  101,
		Operator: bobEP,
	}).AwaitTimeout(time.Second)
	if err != nil {
		t.Fatalf("开启秘藏宝箱失败: %v", err)
	}
	chestAck := chestVal.(*sspb.CrossClaimMultiRealmChestAck)
	if chestAck.GetCode() != pb_common.ErrCode_OK || chestAck.GetRewardId() != 2001 || chestAck.GetRewardCount() != 80 {
		t.Fatalf("秘藏宝箱奖励不符合配置: %+v", chestAck)
	}
	dupChestVal, _ := tree.Request(roomPID, &sspb.CrossClaimMultiRealmChestReq{
		RoomId:   roomID,
		PointId:  101,
		Operator: aliceEP,
	}).AwaitTimeout(time.Second)
	if dupChestVal.(*sspb.CrossClaimMultiRealmChestAck).GetCode() == pb_common.ErrCode_OK {
		t.Fatalf("已开启的公共秘藏宝箱不应被二次开启")
	}
}
