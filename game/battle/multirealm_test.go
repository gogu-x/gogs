package battle

import (
	"testing"

	"github.com/gogu-x/gogs/def"
	"github.com/gogu-x/gogs/game/cross"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
	"github.com/gogu-x/gogs/pb/sspb"
	"github.com/gogu-x/tree"
	"github.com/google/uuid"
)

type multiRealmBattleTransport struct {
	realmTransport
	crossCalls []*cross.CallRoom
}

// Lookup 为战斗客户端同时提供玩家网关与跨服客户端地址。
func (f *multiRealmBattleTransport) Lookup(name string) (tree.PID, bool) {
	if name == def.CrossClient {
		return tree.PID{ID: 2}, true
	}
	return f.realmTransport.Lookup(name)
}

// RequestCallback 捕获战斗客户端向 CrossClient 发出的绑定或中止请求。
func (f *multiRealmBattleTransport) RequestCallback(_ tree.PID, msg interface{}, cb func(tree.Context, interface{}, error)) *tree.Envelope {
	if call, ok := msg.(*cross.CallRoom); ok {
		f.crossCalls = append(f.crossCalls, call)
	}
	if cb != nil {
		cb(f, nil, nil)
	}
	return nil
}

// TestMultiRealmBattleBindJoinAndSettle 验证多人秘境开放战斗创建回绑、队友按自路由编号助战及结算房间归属。
func TestMultiRealmBattleBindJoinAndSettle(t *testing.T) {
	f := &multiRealmBattleTransport{realmTransport: realmTransport{online: true}}
	client := New(f, f, 1, 1)
	client.serverOpened = true

	roomID := def.CrossRoomID(1, 1, uuid.NewString())
	battleID := def.BattleRoomID(1, 2, uuid.NewString())

	// 1. 发起者必须带 AllowJoin=true、RoomId、RealmId、RealmPointId 与怪物组。
	createReq := &pb.StartBattleReq{
		UID:                  1001,
		BattleType:           pb.BattleType_BATTLE_TYPE_MULTI_REALM,
		AllowJoin:            true,
		RoomId:               roomID,
		RealmId:              "bamboo",
		RealmPointId:         4,
		MonsterGroupConfigId: 31,
		AttackerRoles:        []*pb.Role{{RoleId: "1001-role", RoleConfigId: 1}},
	}
	client.begin(f, &Begin{Request: createReq})
	if f.err != nil || len(f.requests) != 1 {
		t.Fatalf("多人秘境发起开战失败: err=%v requests=%d", f.err, len(f.requests))
	}

	// 收到 BattleCreatedNtf 时应自动向 CrossClient 发送 CrossBindMultiRealmBattleReq。
	client.created(f, &pb.BattleCreatedNtf{
		Uid:      1001,
		BattleId: battleID,
		Controls: []*pb.BattleControl{{UnitId: "1001-role"}},
	})
	if len(f.crossCalls) != 1 {
		t.Fatalf("首次收到 BattleCreatedNtf 未向跨服房间回绑战斗编号: calls=%d", len(f.crossCalls))
	}
	bindMsg, ok := f.crossCalls[0].Message.(*sspb.CrossBindMultiRealmBattleReq)
	if !ok || bindMsg.GetRoomId() != roomID || bindMsg.GetPointId() != 4 || bindMsg.GetBattleId() != battleID {
		t.Fatalf("回绑消息内容错误: %+v", f.crossCalls[0].Message)
	}

	// 2. 队友凭 JoinBattleId 加入同一场多人秘境开放战斗（AllowJoin=false）。
	joinReq := &pb.StartBattleReq{
		UID:                  1002,
		BattleType:           pb.BattleType_BATTLE_TYPE_MULTI_REALM,
		AllowJoin:            false,
		JoinBattleId:         battleID,
		RoomId:               roomID,
		RealmId:              "bamboo",
		RealmPointId:         4,
		MonsterGroupConfigId: 31,
		AttackerRoles:        []*pb.Role{{RoleId: "1002-role", RoleConfigId: 1}},
	}
	client.begin(f, &Begin{Request: joinReq})
	if f.err != nil || len(f.requests) != 2 {
		t.Fatalf("多人秘境队友助战加入失败: err=%v requests=%d", f.err, len(f.requests))
	}
	client.created(f, &pb.BattleCreatedNtf{
		Uid:      1002,
		BattleId: battleID,
		Controls: []*pb.BattleControl{{UnitId: "player-1002-1002-role"}},
	})
	if len(f.crossCalls) != 1 {
		t.Fatalf("助战加入不应重复触发战斗创建回绑: calls=%d", len(f.crossCalls))
	}

	// 3. 终局结算应为每名参战者保留 RoomID、RealmID 与 RealmPointID。
	for _, uid := range []uint64{1001, 1002} {
		client.finished(f, &pb.BattleFinishedNtf{
			Uid:        uid,
			BattleId:   battleID,
			BattleType: pb.BattleType_BATTLE_TYPE_MULTI_REALM,
			Outcome:    pb.BattleOutcome_BATTLE_OUTCOME_ATTACKER_WIN,
		})
	}
	if len(f.results) != 2 {
		t.Fatalf("两名参战者均应收到独立结算: count=%d", len(f.results))
	}
	for _, res := range f.results {
		if res.RoomID != roomID || res.RealmID != "bamboo" || res.RealmPointID != 4 {
			t.Fatalf("多人秘境结算丢失房间或点位归属: %+v", res)
		}
	}
}
