package battle

import (
	"slices"
	"testing"

	"github.com/gogu-x/gogs/def"
	"github.com/gogu-x/gogs/ipb"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
	"github.com/gogu-x/tree"
)

// realmTransport 记录请求、玩家结算入队、终局推送和 Battle 确认的先后关系。
type realmTransport struct {
	tree.Context
	online   bool
	err      error
	requests []*pb.StartBattleReq
	results  []*Settlement
	order    []string
}

// Pick 使用固定的测试节点，避免连接服务发现。
func (*realmTransport) Pick() (Node, error) { return Node{ServerID: 1, NodeID: 2}, nil }

// Start 缓存实际送给 Battle 的创建和快照请求。
func (f *realmTransport) Start(_ Node, req *pb.StartBattleReq) error {
	f.requests = append(f.requests, req)
	return nil
}

// Confirm 记录一次终局业务确认。
func (f *realmTransport) Confirm(Node, *pb.BattleResultConfirmedNtf) error {
	f.order = append(f.order, "confirm")
	return nil
}

// Response 记录创建或重连请求的错误。
func (f *realmTransport) Response(_ interface{}, err error) { f.err = err }

// Lookup 始终提供玩家目录，允许测试玩家不在线时的结算。
func (f *realmTransport) Lookup(name string) (tree.PID, bool) {
	return tree.PID{ID: 1}, name == def.GameGate || f.online
}

// TrySend 记录玩家结算和发给当前会话的结束通知。
func (f *realmTransport) TrySend(_ tree.PID, value interface{}) bool {
	if msg, ok := value.(*ipb.DeliverToPlayer); ok {
		f.results = append(f.results, msg.Payload.(*Settlement))
		f.order = append(f.order, "settle")
	}
	if msg, ok := value.(*ipb.PushToMsg); ok {
		if _, done := msg.Msg.(*pb.BattleFinishedNtf); done {
			f.order = append(f.order, "finished")
		}
	}
	return true
}

// realmRequest 生成服务端组装后的秘境开战快照。
func realmRequest() *pb.StartBattleReq {
	return &pb.StartBattleReq{UID: 12, BattleType: pb.BattleType_BATTLE_TYPE_REALM, RealmId: "bamboo",
		RealmPointId: 4, MonsterGroupConfigId: 31, AttackerRoles: []*pb.Role{{RoleId: "hero", RoleConfigId: 1}}}
}

// TestRealmSettleFromOriginalRequest 验证重连、错点请求和重复结束消息均不改变最初选中的秘境点。
func TestRealmSettleFromOriginalRequest(t *testing.T) {
	f := &realmTransport{online: true}
	client := New(f, f, 7, 8)
	client.serverOpened = true
	req := realmRequest()
	client.begin(f, &Begin{Request: req})
	if f.err != nil || len(f.requests) != 1 {
		t.Fatalf("秘境开战失败 %v", f.err)
	}
	req.RealmPointId = 99
	req.RealmId = "lake"
	client.created(f, &pb.BattleCreatedNtf{Uid: 12, BattleId: "battle", Controls: []*pb.BattleControl{{UnitId: "hero"}}})
	client.begin(f, &Begin{Request: req})
	if f.err != ErrInProgress || len(f.requests) != 1 {
		t.Fatal("同一玩家不可在战斗中切换到其他怪物")
	}
	reconnect := realmRequest()
	reconnect.MonsterGroupConfigId = 65
	client.begin(f, &Begin{Request: reconnect})
	client.action(f, &pb.BattleActionNtf{Uid: 12, BattleId: "battle", Event: &pb.BattleEvent{Sequence: 3}})
	if f.err != nil || len(f.requests) != 3 {
		t.Fatalf("原点重连和缺号应分别请求快照 %v", f.requests)
	}
	for _, q := range f.requests[1:] {
		if q.GetJoinBattleId() != "battle" || q.GetRealmId() != "bamboo" || q.GetRealmPointId() != 4 ||
			q.GetMonsterGroupConfigId() != 31 || q.GetAllowJoin() || q.GetUID() != 12 {
			t.Fatalf("重连未采用原始请求 %v", q)
		}
	}
	win := &pb.BattleFinishedNtf{Uid: 12, BattleId: "battle", BattleType: pb.BattleType_BATTLE_TYPE_REALM, Outcome: pb.BattleOutcome_BATTLE_OUTCOME_ATTACKER_WIN}
	client.finished(f, &pb.BattleFinishedNtf{Uid: 12, BattleId: "other", BattleType: win.BattleType})
	client.finished(f, &pb.BattleFinishedNtf{Uid: 13, BattleId: "battle", BattleType: win.BattleType})
	client.finished(f, &pb.BattleFinishedNtf{Uid: 12, BattleId: "battle", BattleType: pb.BattleType_BATTLE_TYPE_TOWER})
	if len(f.order) != 0 {
		t.Fatalf("错误结算了非本场结果 %v", f.order)
	}
	client.finished(f, win)
	client.finished(f, win)
	if !slices.Equal(f.order, []string{"settle", "finished", "confirm", "confirm"}) || len(f.results) != 1 {
		t.Fatalf("结算去重或顺序错误 %v", f.order)
	}
	s := f.results[0]
	if s.RealmOwnerUID != 12 || s.RealmID != "bamboo" || s.RealmPointID != 4 || s.Outcome != win.Outcome || !s.IsParticipant(12) {
		t.Fatalf("结算未绑定原始点位 %+v", s)
	}
}

// TestRealmPrivateAndOffline 验证拒绝组队开战、丢失初始推送后离线结算及下一场爬塔不串点。
func TestRealmPrivateAndOffline(t *testing.T) {
	f := &realmTransport{}
	client := New(f, f, 7, 8)
	client.serverOpened = true
	for _, change := range []func(*pb.StartBattleReq){
		func(r *pb.StartBattleReq) { r.AllowJoin = true },
		func(r *pb.StartBattleReq) { r.JoinBattleId = "other" },
		func(r *pb.StartBattleReq) { r.InitialMembers = []*pb.InitialBattleMember{{Uid: 15}} },
	} {
		req := realmRequest()
		change(req)
		client.begin(f, &Begin{Request: req})
		if f.err != ErrInvalidRequest || len(f.requests) != 0 {
			t.Fatalf("错误接受组队请求 %v", req)
		}
	}
	client.begin(f, &Begin{Request: realmRequest()})
	client.finished(f, &pb.BattleFinishedNtf{Uid: 12, BattleId: "offline", BattleType: pb.BattleType_BATTLE_TYPE_REALM, Outcome: pb.BattleOutcome_BATTLE_OUTCOME_DEFENDER_WIN})
	if !slices.Equal(f.order, []string{"settle", "confirm"}) || f.results[0].RealmPointID != 4 || f.results[0].Outcome != pb.BattleOutcome_BATTLE_OUTCOME_DEFENDER_WIN {
		t.Fatalf("离线失败结果错误 %+v", f.results)
	}
	client.begin(f, &Begin{Request: &pb.StartBattleReq{UID: 12, BattleType: pb.BattleType_BATTLE_TYPE_TOWER}})
	client.finished(f, &pb.BattleFinishedNtf{Uid: 12, BattleId: "tower", BattleType: pb.BattleType_BATTLE_TYPE_TOWER})
	if len(f.results) != 2 || f.results[1].RealmOwnerUID != 0 || f.results[1].RealmID != "" || f.results[1].RealmPointID != 0 {
		t.Fatal("后续爬塔战斗混入秘境信息")
	}
}
