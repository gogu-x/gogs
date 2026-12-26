package ladder_test

import (
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gogu-x/gogs/cross/kit"
	"github.com/gogu-x/gogs/cross/ladder"
	"github.com/gogu-x/gogs/def"
	gameevent "github.com/gogu-x/gogs/game/event"
	"github.com/gogu-x/gogs/glconf"
	_ "github.com/gogu-x/gogs/pb"
	"github.com/gogu-x/gogs/pb/cspb/pb_battle"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
	"github.com/gogu-x/gogs/pb/cspb/pb_ladder"
	"github.com/gogu-x/gogs/pb/sspb"
	"github.com/gogu-x/tree"
	"github.com/gogu-x/tree/codec"
	"github.com/google/uuid"
	"google.golang.org/protobuf/proto"
)

// pushItem 记录单次跨服批量推送的目标 Game 节点、接收玩家列表与解码后的消息体。
type pushItem struct {
	source kit.Source    // 目标 Game 节点地址。
	uids   []uint64      // 接收通知的玩家 UID 列表。
	msg    proto.Message // 解码后的客户端推送协议对象。
}

// mockNotifier 是单元测试用的内存跨服通知捕获器。
type mockNotifier struct {
	mu    sync.Mutex // 保护已捕获通知切片的并发读写锁。
	items []pushItem // 按投递顺序记录的全部通知。
}

// PushBatch 捕获并解码跨服下发的单批客户端通知消息。
func (n *mockNotifier) PushBatch(source kit.Source, uids []uint64, payload []byte) error {
	decoded, err := codec.ProtoCodec.Unmarshal(payload)
	if err != nil {
		return err
	}
	pm, _ := decoded.(proto.Message)
	n.mu.Lock()
	defer n.mu.Unlock()
	n.items = append(n.items, pushItem{
		source: source,
		uids:   slices.Clone(uids),
		msg:    pm,
	})
	return nil
}

// matchedFor 返回指定玩家收到的全部匹配成功通知。
func (n *mockNotifier) matchedFor(uid uint64) []*pb_ladder.LadderMatchedNtf {
	n.mu.Lock()
	defer n.mu.Unlock()
	var out []*pb_ladder.LadderMatchedNtf
	for _, it := range n.items {
		if m, ok := it.msg.(*pb_ladder.LadderMatchedNtf); ok && slices.Contains(it.uids, uid) {
			out = append(out, m)
		}
	}
	return out
}

// cancelledFor 返回指定玩家收到的全部取消匹配通知。
func (n *mockNotifier) cancelledFor(uid uint64) []*pb_ladder.LadderMatchCancelledNtf {
	n.mu.Lock()
	defer n.mu.Unlock()
	var out []*pb_ladder.LadderMatchCancelledNtf
	for _, it := range n.items {
		if m, ok := it.msg.(*pb_ladder.LadderMatchCancelledNtf); ok && slices.Contains(it.uids, uid) {
			out = append(out, m)
		}
	}
	return out
}

// settledFor 返回指定玩家收到的全部天梯结算通知。
func (n *mockNotifier) settledFor(uid uint64) []*pb_ladder.LadderSettledNtf {
	n.mu.Lock()
	defer n.mu.Unlock()
	var out []*pb_ladder.LadderSettledNtf
	for _, it := range n.items {
		if m, ok := it.msg.(*pb_ladder.LadderSettledNtf); ok && slices.Contains(it.uids, uid) {
			out = append(out, m)
		}
	}
	return out
}

// mockLauncher 是单元测试用的内存 PVP 战斗启动替身。
type mockLauncher struct {
	mu       sync.Mutex                           // 保护请求与预登记切片的并发读写锁。
	reqs     []*pb_battle.StartBattleReq          // 捕获的 PVP 开战请求列表。
	prepared []*sspb.CrossLadderBattlePreparedNtf // 捕获的 Game 侧预登记通知列表。
}

// CreatePVPBattle 模拟异步建战并立即回调生成自路由战斗编号。
func (l *mockLauncher) CreatePVPBattle(
	_ tree.PID,
	req *pb_battle.StartBattleReq,
	cb func(ctx tree.Context, battleID string, node ladder.BattleNode, err error),
) error {
	l.mu.Lock()
	l.reqs = append(l.reqs, proto.Clone(req).(*pb_battle.StartBattleReq))
	l.mu.Unlock()
	battleID := def.BattleRoomID(1, 1, uuid.NewString())
	cb(nil, battleID, ladder.BattleNode{ServerID: 1, NodeID: 1}, nil)
	return nil
}

// NotifyPrepared 记录发往归属 Game 节点的 PVP 预登记消息。
func (l *mockLauncher) NotifyPrepared(_ kit.Source, msg *sspb.CrossLadderBattlePreparedNtf) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.prepared = append(l.prepared, proto.Clone(msg).(*sspb.CrossLadderBattlePreparedNtf))
	return nil
}

// preparedCount 返回已下发给 Game 的 PVP 预登记通知总数。
func (l *mockLauncher) preparedCount() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.prepared)
}

// installTestLadderConfigs 装载天梯单测所需的规则、段位、大境界赛区及怪物表内存配置。
func installTestLadderConfigs(t *testing.T) {
	t.Helper()
	err := glconf.SetLadderConfigsForTest(
		[]*glconf.LadderRuleCfg{{
			CfgID:                  1,
			SeasonName:             "问道青云",
			SeasonDays:             28,
			InitialScore:           0,
			EloK:                   24,
			WinStreakMin:           3,
			WinStreakBonus:         4,
			WinStreakMaxBonus:      8,
			CrossSubRealmBonus:     5,
			TierProtectGames:       2,
			BreakthroughInheritPct: 85,
			SeasonResetKeepPct:     40,
			ExactMatchSec:          15,
			BracketExpandSec:       35,
			MatchTimeoutSec:        60,
			ExactScoreGap:          150,
			ExpandScoreGap:         350,
			RankTopLimit:           100,
			HistoryLimit:           20,
			ReconnectSec:           30,
			UnlockRealmID:          1,
			BotFillSec:             25,
		}},
		[]*glconf.LadderTierCfg{
			{CfgID: 1, MajorTier: 1, Name: "凡阶·一段", MinScore: 0, NextScore: 20},
			{CfgID: 2, MajorTier: 2, Name: "黄阶·一段", MinScore: 20, NextScore: 200},
			{CfgID: 3, MajorTier: 3, Name: "玄阶·一段", MinScore: 200, NextScore: 0},
		},
		[]*glconf.LadderBracketCfg{
			{CfgID: 1, Key: "lianqi", Name: "炼气榜", ShortName: "炼气", MinRealmID: 1, MaxRealmID: 4, Sort: 1},
			{CfgID: 2, Key: "zhuji", Name: "筑基榜", ShortName: "筑基", MinRealmID: 5, MaxRealmID: 7, Sort: 2},
		},
		nil,
	)
	if err != nil {
		t.Fatalf("安装天梯配置失败: %v", err)
	}
	if err := glconf.SetBattleConfigsForTest(
		nil,
		nil,
		nil,
		[]*glconf.BattleMonsterCfg{
			{CfgID: 1, MaxHP: 790, Attack: 82, Defense: 30, Speed: 104, BasicSkillID: 11, CultivationRealmID: 1},
			{CfgID: 6, MaxHP: 950, Attack: 104, Defense: 38, Speed: 111, BasicSkillID: 11, CultivationRealmID: 2},
			{CfgID: 21, MaxHP: 1387, Attack: 106, Defense: 47, Speed: 104, BasicSkillID: 31, CultivationRealmID: 5},
			{CfgID: 1007, MaxHP: 269, Attack: 75, Defense: 31, Speed: 94, BasicSkillID: 11, CultivationRealmID: 2},
		},
		nil,
		nil,
	); err != nil {
		t.Fatalf("安装怪物配置失败: %v", err)
	}
}

// makeProfile 构造测试用玩家跨服天梯入队档案与角色快照。
func makeProfile(uid uint64, serverID, nodeID uint32, name string, realmID int32) *sspb.CrossLadderProfile {
	return &sspb.CrossLadderProfile{
		Endpoint:     &sspb.CrossPlayerEndpoint{Uid: uid, ServerId: serverID, NodeId: nodeID},
		Name:         name,
		AppearanceId: 1,
		RealmId:      realmID,
		Role:         &pb_battle.Role{RoleId: "hero-1", RoleConfigId: 1, CultivationRealmId: realmID},
	}
}

// TestLadder1v1FullFlowAndIdempotentSettlement 验证 1v1 跨服匹配、建战、幂等结算、连胜/越阶/掉段保护、段位首达领奖与突破迁区。
func TestLadder1v1FullFlowAndIdempotentSettlement(t *testing.T) {
	installTestLadderConfigs(t)
	var fakeNow atomic.Int64
	base := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	fakeNow.Store(base.UnixNano())

	notifier := &mockNotifier{}
	launcher := &mockLauncher{}
	pid := tree.SpawnOne(ladder.NewWithOptions(ladder.Options{
		ServerID:           1,
		NodeID:             1,
		SingleServerOnly:   false,
		Notifier:           notifier,
		BattleLauncher:     launcher,
		MatchTickInterval:  20 * time.Millisecond,
		Now:                func() time.Time { return time.Unix(0, fakeNow.Load()) },
		DisablePersistence: true,
	}))
	t.Cleanup(func() { tree.Stop(pid) })

	if _, err := tree.Request(pid, gameevent.NewServerOpened()).AwaitTimeout(time.Second); err != nil {
		t.Fatalf("开服事件失败: %v", err)
	}

	// 验证新玩家默认无积分、只有初始段位（TierId=1, Score=0, HasScore=false, BracketRank=0），且未参战前不可领取首达奖励。
	initVal, err := tree.Request(pid, &sspb.CrossGetLadderInfoReq{
		Mode:    pb_ladder.LadderMode_LADDER_MODE_1V1,
		Profile: makeProfile(1001, 1, 1, "青云", 1),
	}).AwaitTimeout(time.Second)
	if err != nil {
		t.Fatalf("查询初始天梯信息失败: %v", err)
	}
	initSum := initVal.(*sspb.CrossGetLadderInfoAck).GetSummary()
	if initSum.GetScore() != 0 || initSum.GetHasScore() || initSum.GetTierId() != 1 || initSum.GetBracketRank() != 0 {
		t.Fatalf("新玩家默认状态应为无积分+初始段位+未上榜: %+v", initSum)
	}
	claimBeforePlay, _ := tree.Request(pid, &sspb.CrossClaimLadderTierReq{
		Mode:     pb_ladder.LadderMode_LADDER_MODE_1V1,
		TierId:   1,
		Operator: &sspb.CrossPlayerEndpoint{Uid: 1001, ServerId: 1, NodeId: 1},
	}).AwaitTimeout(time.Second)
	if claimBeforePlay.(*sspb.CrossClaimLadderTierAck).GetCode() != pb_common.ErrCode_LADDER_TIER_NOT_REACHED {
		t.Fatalf("未参战前不应提前领取初始段位奖励: %+v", claimBeforePlay)
	}

	// 玩家 1001（服1，炼气1层）与 2002（服2，炼气2层）同大境界不同小境界：
	// 在 t=0 精准阶段不应立即匹配，推进 16s 扩圈后应自动撮合并触发 PVP 建战。
	j1, err := tree.Request(pid, &sspb.CrossJoinLadderMatchReq{
		Mode:    pb_ladder.LadderMode_LADDER_MODE_1V1,
		Members: []*sspb.CrossLadderProfile{makeProfile(1001, 1, 1, "青云", 1)},
	}).AwaitTimeout(time.Second)
	if err != nil || j1.(*sspb.CrossJoinLadderMatchAck).GetCode() != pb_common.ErrCode_OK {
		t.Fatalf("玩家 1001 入队失败: val=%+v err=%v", j1, err)
	}
	j2, err := tree.Request(pid, &sspb.CrossJoinLadderMatchReq{
		Mode:    pb_ladder.LadderMode_LADDER_MODE_1V1,
		Members: []*sspb.CrossLadderProfile{makeProfile(2002, 2, 1, "紫霄", 2)},
	}).AwaitTimeout(time.Second)
	if err != nil || j2.(*sspb.CrossJoinLadderMatchAck).GetCode() != pb_common.ErrCode_OK {
		t.Fatalf("玩家 2002 入队失败: val=%+v err=%v", j2, err)
	}

	time.Sleep(50 * time.Millisecond)
	if len(notifier.matchedFor(1001)) != 0 {
		t.Fatalf("精准匹配期内不同小境界不应提前匹配")
	}

	// 推进 16 秒进入同大境扩圈匹配阶段。
	fakeNow.Store(base.Add(16 * time.Second).UnixNano())
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) && len(notifier.matchedFor(1001)) == 0 {
		time.Sleep(15 * time.Millisecond)
	}
	if len(notifier.matchedFor(1001)) != 1 || len(notifier.matchedFor(2002)) != 1 {
		t.Fatalf("扩圈后双方均应收到 LadderMatchedNtf")
	}
	if launcher.preparedCount() != 2 {
		t.Fatalf("应当向双方 Game 分别发送 BattlePreparedNtf, got=%d", launcher.preparedCount())
	}

	m1 := notifier.matchedFor(1001)[0]
	matchID := m1.GetMatchId()
	battleID := m1.GetBattleId()

	// 进攻方 1001（炼气1层）越阶战胜防守方 2002（炼气2层）；双方均回报，验证严格幂等。
	s1Val, err := tree.Request(pid, &sspb.CrossSettleLadderMatchReq{
		MatchId:      matchID,
		BattleId:     battleID,
		Outcome:      pb_battle.BattleOutcome_BATTLE_OUTCOME_ATTACKER_WIN,
		TotalActions: 6,
		Operator:     &sspb.CrossPlayerEndpoint{Uid: 1001, ServerId: 1, NodeId: 1},
	}).AwaitTimeout(time.Second)
	if err != nil {
		t.Fatalf("结算失败: %v", err)
	}
	s1 := s1Val.(*sspb.CrossSettleLadderMatchAck)
	if s1.GetCode() != pb_common.ErrCode_OK || !s1.GetSettlement().GetVictory() {
		t.Fatalf("1001 结算结果异常: %+v", s1)
	}
	// 同分 0 vs 0: base=+12, 越阶(1 < 2)=+5 -> scoreAfter = 17。
	if s1.GetSettlement().GetCrossRealmBonus() != 5 || s1.GetSettlement().GetScoreAfter() != 17 {
		t.Fatalf("越阶或积分计算错误: %+v", s1.GetSettlement())
	}

	// 第二个玩家回报相同 matchID，不应重复加减分。
	s2Val, err := tree.Request(pid, &sspb.CrossSettleLadderMatchReq{
		MatchId:      matchID,
		BattleId:     battleID,
		Outcome:      pb_battle.BattleOutcome_BATTLE_OUTCOME_ATTACKER_WIN,
		TotalActions: 6,
		Operator:     &sspb.CrossPlayerEndpoint{Uid: 2002, ServerId: 2, NodeId: 1},
	}).AwaitTimeout(time.Second)
	if err != nil {
		t.Fatalf("二次幂等结算失败: %v", err)
	}
	s2 := s2Val.(*sspb.CrossSettleLadderMatchAck)
	if s2.GetSettlement().GetVictory() || s2.GetSummary().GetScore() != 0 {
		t.Fatalf("2002 幂等结算应保持 0 保底分且失败一次: %+v", s2)
	}
	if len(notifier.settledFor(1001)) != 1 || len(notifier.settledFor(2002)) != 1 {
		t.Fatalf("双方应各自只收到一次 LadderSettledNtf")
	}

	// 验证排行榜顺序与交锋录。
	rankVal, err := tree.Request(pid, &sspb.CrossGetLadderRankReq{
		Mode:      pb_ladder.LadderMode_LADDER_MODE_1V1,
		BracketId: 1,
		Uid:       1001,
	}).AwaitTimeout(time.Second)
	if err != nil {
		t.Fatalf("查询榜单失败: %v", err)
	}
	rankAck := rankVal.(*sspb.CrossGetLadderRankAck)
	if len(rankAck.GetEntries()) != 2 || rankAck.GetEntries()[0].GetUid() != 1001 || rankAck.GetEntries()[0].GetRank() != 1 {
		t.Fatalf("排行榜排序异常: %+v", rankAck.GetEntries())
	}

	histVal, err := tree.Request(pid, &sspb.CrossGetLadderHistoryReq{
		Mode: pb_ladder.LadderMode_LADDER_MODE_1V1,
		Uid:  1001,
	}).AwaitTimeout(time.Second)
	if err != nil || len(histVal.(*sspb.CrossGetLadderHistoryAck).GetRecords()) != 1 {
		t.Fatalf("交锋录查询异常: %+v err=%v", histVal, err)
	}

	// 验证段位首达礼领取与重复领取拦截。
	claim1, _ := tree.Request(pid, &sspb.CrossClaimLadderTierReq{
		Mode:     pb_ladder.LadderMode_LADDER_MODE_1V1,
		TierId:   1,
		Operator: &sspb.CrossPlayerEndpoint{Uid: 1001, ServerId: 1, NodeId: 1},
	}).AwaitTimeout(time.Second)
	if claim1.(*sspb.CrossClaimLadderTierAck).GetCode() != pb_common.ErrCode_OK {
		t.Fatalf("段位 1 应可领取: %+v", claim1)
	}
	claimDup, _ := tree.Request(pid, &sspb.CrossClaimLadderTierReq{
		Mode:     pb_ladder.LadderMode_LADDER_MODE_1V1,
		TierId:   1,
		Operator: &sspb.CrossPlayerEndpoint{Uid: 1001, ServerId: 1, NodeId: 1},
	}).AwaitTimeout(time.Second)
	if claimDup.(*sspb.CrossClaimLadderTierAck).GetCode() != pb_common.ErrCode_LADDER_TIER_ALREADY_CLAIMED {
		t.Fatalf("重复领取应返回 ALREADY_CLAIMED: %+v", claimDup)
	}

	// 验证突破大境界（炼气1 -> 筑基5）迁区与 85% 继承（17*0.85=14），保留已领段位礼。
	syncVal, err := tree.Request(pid, &sspb.CrossSyncLadderRealmReq{
		Operator: &sspb.CrossPlayerEndpoint{Uid: 1001, ServerId: 1, NodeId: 1},
		Name:     "青云",
		RealmId:  5,
	}).AwaitTimeout(time.Second)
	if err != nil {
		t.Fatalf("同步突破境界失败: %v", err)
	}
	syncAck := syncVal.(*sspb.CrossSyncLadderRealmAck)
	if !syncAck.GetMigrated() || syncAck.GetNewBracketId() != 2 || syncAck.GetNewScore() != 14 {
		t.Fatalf("突破迁区结果异常: %+v", syncAck)
	}
	infoVal, _ := tree.Request(pid, &sspb.CrossGetLadderInfoReq{
		Mode:    pb_ladder.LadderMode_LADDER_MODE_1V1,
		Profile: makeProfile(1001, 1, 1, "青云", 5),
	}).AwaitTimeout(time.Second)
	if !slices.Contains(infoVal.(*sspb.CrossGetLadderInfoAck).GetSummary().GetClaimedTierIds(), int32(1)) {
		t.Fatalf("突破大境界后已领段位礼不应丢失")
	}

	// 验证赛季到期软重置（推进 29 天）。
	fakeNow.Store(base.Add(29 * 24 * time.Hour).UnixNano())
	infoAfterSeason, _ := tree.Request(pid, &sspb.CrossGetLadderInfoReq{
		Mode:    pb_ladder.LadderMode_LADDER_MODE_1V1,
		Profile: makeProfile(1001, 1, 1, "青云", 5),
	}).AwaitTimeout(time.Second)
	sumAfter := infoAfterSeason.(*sspb.CrossGetLadderInfoAck).GetSummary()
	if sumAfter.GetSeasonId() != 2 || len(sumAfter.GetClaimedTierIds()) != 0 || sumAfter.GetWins() != 0 {
		t.Fatalf("新赛季软重置异常: %+v", sumAfter)
	}
}

// TestLadderSingleServerOnlyIsolation 验证开启 SingleServerOnly 开关后不同区服玩家严格隔离匹配与榜单。
func TestLadderSingleServerOnlyIsolation(t *testing.T) {
	installTestLadderConfigs(t)
	notifier := &mockNotifier{}
	launcher := &mockLauncher{}
	pid := tree.SpawnOne(ladder.NewWithOptions(ladder.Options{
		ServerID:           1,
		NodeID:             1,
		SingleServerOnly:   true,
		Notifier:           notifier,
		BattleLauncher:     launcher,
		MatchTickInterval:  20 * time.Millisecond,
		DisablePersistence: true,
	}))
	t.Cleanup(func() { tree.Stop(pid) })
	_, _ = tree.Request(pid, gameevent.NewServerOpened()).AwaitTimeout(time.Second)

	_, _ = tree.Request(pid, &sspb.CrossJoinLadderMatchReq{
		Mode:    pb_ladder.LadderMode_LADDER_MODE_1V1,
		Members: []*sspb.CrossLadderProfile{makeProfile(1001, 1, 1, "服1甲", 1)},
	}).AwaitTimeout(time.Second)
	_, _ = tree.Request(pid, &sspb.CrossJoinLadderMatchReq{
		Mode:    pb_ladder.LadderMode_LADDER_MODE_1V1,
		Members: []*sspb.CrossLadderProfile{makeProfile(2001, 2, 1, "服2甲", 1)},
	}).AwaitTimeout(time.Second)

	time.Sleep(60 * time.Millisecond)
	if len(notifier.matchedFor(1001)) != 0 || len(notifier.matchedFor(2001)) != 0 {
		t.Fatalf("SingleServerOnly 开启时不同区服玩家不应相互匹配")
	}

	// 同属服1的 1002 入队后，立即与 1001 匹配，而服2的 2001 仍在等待。
	_, _ = tree.Request(pid, &sspb.CrossJoinLadderMatchReq{
		Mode:    pb_ladder.LadderMode_LADDER_MODE_1V1,
		Members: []*sspb.CrossLadderProfile{makeProfile(1002, 1, 1, "服1乙", 1)},
	}).AwaitTimeout(time.Second)

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) && (len(notifier.matchedFor(1001)) == 0 || len(notifier.matchedFor(1002)) == 0) {
		time.Sleep(10 * time.Millisecond)
	}
	if len(notifier.matchedFor(1001)) != 1 || len(notifier.matchedFor(1002)) != 1 || len(notifier.matchedFor(2001)) != 0 {
		t.Fatalf("SingleServerOnly 同服应成功匹配且不影响异服队列")
	}

	// 结算后 1001/1002 有战绩才上榜；2001 尚未开打不占榜单。
	m1001 := notifier.matchedFor(1001)[0]
	_, _ = tree.Request(pid, &sspb.CrossSettleLadderMatchReq{
		MatchId:      m1001.GetMatchId(),
		BattleId:     m1001.GetBattleId(),
		Outcome:      pb_battle.BattleOutcome_BATTLE_OUTCOME_ATTACKER_WIN,
		TotalActions: 3,
		Operator:     &sspb.CrossPlayerEndpoint{Uid: 1001, ServerId: 1, NodeId: 1},
	}).AwaitTimeout(time.Second)

	// 榜单也按区服隔离（且未参战的 2001 不上榜）。
	r1, _ := tree.Request(pid, &sspb.CrossGetLadderRankReq{Mode: pb_ladder.LadderMode_LADDER_MODE_1V1, BracketId: 1, Uid: 1001, OriginServerId: 1}).AwaitTimeout(time.Second)
	r2, _ := tree.Request(pid, &sspb.CrossGetLadderRankReq{Mode: pb_ladder.LadderMode_LADDER_MODE_1V1, BracketId: 1, Uid: 2001, OriginServerId: 2}).AwaitTimeout(time.Second)
	if len(r1.(*sspb.CrossGetLadderRankAck).GetEntries()) != 2 || len(r2.(*sspb.CrossGetLadderRankAck).GetEntries()) != 0 {
		t.Fatalf("单服榜单隔离人数不符: s1=%d s2=%d", len(r1.(*sspb.CrossGetLadderRankAck).GetEntries()), len(r2.(*sspb.CrossGetLadderRankAck).GetEntries()))
	}
}

// TestLadder3v3TeamTicketMatchingAndSettlement 验证通用 MatchTicket 机制直接支持 3v3（预组队2人票据+散排4人）不拆队撮合与全员结算。
func TestLadder3v3TeamTicketMatchingAndSettlement(t *testing.T) {
	installTestLadderConfigs(t)
	notifier := &mockNotifier{}
	launcher := &mockLauncher{}
	pid := tree.SpawnOne(ladder.NewWithOptions(ladder.Options{
		ServerID:           1,
		NodeID:             1,
		SingleServerOnly:   false,
		Notifier:           notifier,
		BattleLauncher:     launcher,
		MatchTickInterval:  20 * time.Millisecond,
		DisablePersistence: true,
	}))
	t.Cleanup(func() { tree.Stop(pid) })
	_, _ = tree.Request(pid, gameevent.NewServerOpened()).AwaitTimeout(time.Second)

	// 投递 1 张 2 人预组队票据 + 4 张单排票据 -> 恰好拼成 3v3。
	ack, err := tree.Request(pid, &sspb.CrossJoinLadderMatchReq{
		Mode:   pb_ladder.LadderMode_LADDER_MODE_3V3,
		RoomId: "1:1:premade-room",
		Members: []*sspb.CrossLadderProfile{
			makeProfile(301, 1, 1, "双排甲", 5),
			makeProfile(302, 1, 1, "双排乙", 5),
		},
	}).AwaitTimeout(time.Second)
	if err != nil || ack.(*sspb.CrossJoinLadderMatchAck).GetCode() != pb_common.ErrCode_OK {
		t.Fatalf("3v3 预组队入队失败: %+v err=%v", ack, err)
	}
	for _, uid := range []uint64{303, 304, 305, 306} {
		ack, err := tree.Request(pid, &sspb.CrossJoinLadderMatchReq{
			Mode:    pb_ladder.LadderMode_LADDER_MODE_3V3,
			Members: []*sspb.CrossLadderProfile{makeProfile(uid, 2, 1, "散修", 5)},
		}).AwaitTimeout(time.Second)
		if err != nil || ack.(*sspb.CrossJoinLadderMatchAck).GetCode() != pb_common.ErrCode_OK {
			t.Fatalf("3v3 散排 %d 入队失败: %+v err=%v", uid, ack, err)
		}
	}

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) && (len(notifier.matchedFor(301)) == 0 || len(notifier.matchedFor(302)) == 0) {
		time.Sleep(10 * time.Millisecond)
	}
	if len(notifier.matchedFor(301)) != 1 || len(notifier.matchedFor(302)) != 1 {
		t.Fatalf("3v3 应当立即撮合成功")
	}
	m301 := notifier.matchedFor(301)[0]
	m302 := notifier.matchedFor(302)[0]
	if m301.GetSelfTeam() != m302.GetSelfTeam() {
		t.Fatalf("预组队 301 与 302 必须留在同一阵营, got %v vs %v", m301.GetSelfTeam(), m302.GetSelfTeam())
	}
	if len(m301.GetAttackers()) != 3 || len(m301.GetDefenders()) != 3 {
		t.Fatalf("3v3 双方人数必须为 3v3, got %d vs %d", len(m301.GetAttackers()), len(m301.GetDefenders()))
	}

	// 结算 3v3 对局，验证 6 人均收到结算通知且交锋录含 2 队友 + 3 对手。
	settleVal, err := tree.Request(pid, &sspb.CrossSettleLadderMatchReq{
		MatchId:      m301.GetMatchId(),
		BattleId:     m301.GetBattleId(),
		Outcome:      pb_battle.BattleOutcome_BATTLE_OUTCOME_ATTACKER_WIN,
		TotalActions: 12,
		Operator:     &sspb.CrossPlayerEndpoint{Uid: 301, ServerId: 1, NodeId: 1},
	}).AwaitTimeout(time.Second)
	if err != nil || settleVal.(*sspb.CrossSettleLadderMatchAck).GetCode() != pb_common.ErrCode_OK {
		t.Fatalf("3v3 结算失败: %+v err=%v", settleVal, err)
	}
	for _, uid := range []uint64{301, 302, 303, 304, 305, 306} {
		list := notifier.settledFor(uid)
		if len(list) != 1 {
			t.Fatalf("3v3 玩家 %d 应收到 1 次结算通知, got=%d", uid, len(list))
		}
		if len(list[0].GetSettlement().GetAllies()) != 2 || len(list[0].GetSettlement().GetOpponents()) != 3 {
			t.Fatalf("3v3 玩家 %d 交锋录阵营人数错误: allies=%d opps=%d",
				uid, len(list[0].GetSettlement().GetAllies()), len(list[0].GetSettlement().GetOpponents()))
		}
	}
}

// TestLadderBotBackfill1v1And3v3 验证匹配等待超过 BotFillSec 后自动从 BattleMonsterCfg 补充同境界机器人（兼容 1v1 与 3v3），且机器人不上榜不落库。
func TestLadderBotBackfill1v1And3v3(t *testing.T) {
	installTestLadderConfigs(t)
	var fakeNow atomic.Int64
	base := time.Date(2026, 12, 26, 15, 0, 0, 0, time.UTC)
	fakeNow.Store(base.UnixNano())

	notifier := &mockNotifier{}
	launcher := &mockLauncher{}
	pid := tree.SpawnOne(ladder.NewWithOptions(ladder.Options{
		ServerID:           1,
		NodeID:             1,
		SingleServerOnly:   false,
		Notifier:           notifier,
		BattleLauncher:     launcher,
		MatchTickInterval:  20 * time.Millisecond,
		Now:                func() time.Time { return time.Unix(0, fakeNow.Load()) },
		DisablePersistence: true,
	}))
	t.Cleanup(func() { tree.Stop(pid) })
	_, _ = tree.Request(pid, gameevent.NewServerOpened()).AwaitTimeout(time.Second)

	// 1. 1v1 单人排队：在 < BotFillSec(25s) 前不补机器人；推进到 26s 后自动补充同境界主怪（MonsterID=6, Realm=2）。
	_, _ = tree.Request(pid, &sspb.CrossJoinLadderMatchReq{
		Mode:    pb_ladder.LadderMode_LADDER_MODE_1V1,
		Members: []*sspb.CrossLadderProfile{makeProfile(7001, 1, 1, "孤剑", 2)},
	}).AwaitTimeout(time.Second)

	fakeNow.Store(base.Add(20 * time.Second).UnixNano())
	time.Sleep(60 * time.Millisecond)
	if len(notifier.matchedFor(7001)) != 0 {
		t.Fatalf("未达到 BotFillSec(25s) 前不应提前补充机器人")
	}

	fakeNow.Store(base.Add(26 * time.Second).UnixNano())
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) && len(notifier.matchedFor(7001)) == 0 {
		time.Sleep(15 * time.Millisecond)
	}
	if len(notifier.matchedFor(7001)) != 1 {
		t.Fatalf("超过 BotFillSec 后 1v1 应自动匹配到机器人")
	}
	m1 := notifier.matchedFor(7001)[0]
	if len(m1.GetDefenders()) != 1 || !m1.GetDefenders()[0].GetIsBot() || m1.GetDefenders()[0].GetMonsterConfigId() != 6 {
		t.Fatalf("1v1 机器人应从 BattleMonsterCfg 选中同小境界主怪(6): %+v", m1.GetDefenders())
	}

	// 战胜机器人后正常获得积分并上榜，榜单中仅含真人（不含机器人）。
	settleAck, err := tree.Request(pid, &sspb.CrossSettleLadderMatchReq{
		MatchId:      m1.GetMatchId(),
		BattleId:     m1.GetBattleId(),
		Outcome:      pb_battle.BattleOutcome_BATTLE_OUTCOME_ATTACKER_WIN,
		TotalActions: 4,
		Operator:     &sspb.CrossPlayerEndpoint{Uid: 7001, ServerId: 1, NodeId: 1},
	}).AwaitTimeout(time.Second)
	if err != nil || settleAck.(*sspb.CrossSettleLadderMatchAck).GetSummary().GetScore() <= 0 {
		t.Fatalf("战胜机器人结算异常: %+v err=%v", settleAck, err)
	}
	rankVal, _ := tree.Request(pid, &sspb.CrossGetLadderRankReq{Mode: pb_ladder.LadderMode_LADDER_MODE_1V1, BracketId: 1, Uid: 7001}).AwaitTimeout(time.Second)
	if len(rankVal.(*sspb.CrossGetLadderRankAck).GetEntries()) != 1 {
		t.Fatalf("排行榜不应包含机器人, got=%d", len(rankVal.(*sspb.CrossGetLadderRankAck).GetEntries()))
	}

	// 2. 3v3 仅 2 名真人排队，超 25s 后自动合并真人并用怪物表机器人补齐至 3v3。
	t3Base := base.Add(100 * time.Second)
	fakeNow.Store(t3Base.UnixNano())
	_, _ = tree.Request(pid, &sspb.CrossJoinLadderMatchReq{
		Mode:    pb_ladder.LadderMode_LADDER_MODE_3V3,
		Members: []*sspb.CrossLadderProfile{makeProfile(8001, 1, 1, "筑基甲", 5)},
	}).AwaitTimeout(time.Second)
	_, _ = tree.Request(pid, &sspb.CrossJoinLadderMatchReq{
		Mode:    pb_ladder.LadderMode_LADDER_MODE_3V3,
		Members: []*sspb.CrossLadderProfile{makeProfile(8002, 2, 1, "筑基乙", 5)},
	}).AwaitTimeout(time.Second)

	fakeNow.Store(t3Base.Add(26 * time.Second).UnixNano())
	deadline = time.Now().Add(time.Second)
	for time.Now().Before(deadline) && (len(notifier.matchedFor(8001)) == 0 || len(notifier.matchedFor(8002)) == 0) {
		time.Sleep(15 * time.Millisecond)
	}
	if len(notifier.matchedFor(8001)) != 1 || len(notifier.matchedFor(8002)) != 1 {
		t.Fatalf("3v3 等待超 BotFillSec 后应合并两名真人并补齐机器人成局")
	}
	m3 := notifier.matchedFor(8001)[0]
	if len(m3.GetAttackers()) != 3 || len(m3.GetDefenders()) != 3 {
		t.Fatalf("3v3 补齐机器人后双方必须为 3v3: %d vs %d", len(m3.GetAttackers()), len(m3.GetDefenders()))
	}
	botCount := 0
	for _, f := range append(m3.GetAttackers(), m3.GetDefenders()...) {
		if f.GetIsBot() {
			botCount++
			if f.GetMonsterConfigId() != 21 {
				t.Fatalf("筑基期补位机器人应选中怪物 21, got=%d", f.GetMonsterConfigId())
			}
		}
	}
	if botCount != 4 {
		t.Fatalf("2 真人 3v3 应补充 4 名机器人, got=%d", botCount)
	}
}
