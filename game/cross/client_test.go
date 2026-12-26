package cross

import (
	"errors"
	"testing"
	"time"

	"github.com/gogu-x/gogs/def"
	gameevent "github.com/gogu-x/gogs/game/event"
	"github.com/gogu-x/gogs/ipb"
	_ "github.com/gogu-x/gogs/pb"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
	"github.com/gogu-x/gogs/pb/cspb/pb_room"
	"github.com/gogu-x/gogs/pb/sspb"
	"github.com/gogu-x/tree"
	"github.com/gogu-x/tree/codec"
	"github.com/google/uuid"
	"google.golang.org/protobuf/proto"
)

type stubTransport struct {
	pickedNode  Node
	pickErr     error
	lastNode    Node
	lastTarget  string
	lastMessage proto.Message
	replyValue  interface{}
	replyErr    error
}

// Pick 返回预设的测试跨服节点。
func (s *stubTransport) Pick() (Node, error) {
	return s.pickedNode, s.pickErr
}

// Call 记录跨服调用目标并通过异步回调把预设响应交回调用方。
func (s *stubTransport) Call(node Node, targetActor string, msg proto.Message, _ time.Duration, callerPID tree.PID, cb func(tree.Context, interface{}, error)) error {
	s.lastNode = node
	s.lastTarget = targetActor
	s.lastMessage = msg
	_ = callerPID
	cb(nil, s.replyValue, s.replyErr)
	return nil
}

type fakeSessionAgent struct {
	uid      uint64
	received chan proto.Message
}

// Name 返回模拟网关会话代理的注册名。
func (f *fakeSessionAgent) Name() string { return def.SessionAgentName(f.uid) }

// MailboxSize 返回模拟代理的邮箱大小。
func (f *fakeSessionAgent) MailboxSize() int { return 16 }

// OnInit 实现 Actor 初始化回调。
func (f *fakeSessionAgent) OnInit(_ tree.Context) {}

// OnStop 实现 Actor 停止回调。
func (f *fakeSessionAgent) OnStop(_ tree.Context) {}

// HandleMessage 捕获推送给该在线会话的客户端消息。
func (f *fakeSessionAgent) HandleMessage(_ tree.Context, msg interface{}) {
	if push, ok := msg.(*ipb.PushToMsg); ok {
		if pm, valid := push.Msg.(proto.Message); valid {
			f.received <- pm
		}
	}
}

// multiNodeTransport 是支持返回多 Cross 节点列表的测试传输替身，用于验证主节点确定性路由。
type multiNodeTransport struct {
	stubTransport        // 复用基础单节点测试传输桩。
	nodes         []Node // 模拟服务发现返回的全部存活 Cross 节点列表。
}

// All 返回预设的全部存活 Cross 节点列表副本。
func (m *multiNodeTransport) All() ([]Node, error) {
	return append([]Node(nil), m.nodes...), nil
}

// TestCrossClientPrimaryRouting 验证 CallPrimaryService 总是确定性选中 (ServerID, NodeID) 最小的 Cross 主节点。
func TestCrossClientPrimaryRouting(t *testing.T) {
	stub := &multiNodeTransport{
		stubTransport: stubTransport{
			pickedNode: Node{ServerID: 9, NodeID: 9},
			replyValue: &sspb.CrossGetLadderInfoAck{Code: pb_common.ErrCode_OK},
		},
		nodes: []Node{
			{ServerID: 2, NodeID: 2},
			{ServerID: 1, NodeID: 3},
			{ServerID: 1, NodeID: 1},
		},
	}
	client := New(stub, stub, 1, 1)
	pid := tree.SpawnOne(client)
	t.Cleanup(func() { tree.Stop(pid) })
	if _, err := tree.Request(pid, gameevent.NewServerOpened()).AwaitTimeout(time.Second); err != nil {
		t.Fatalf("开服事件失败: %v", err)
	}
	val, err := tree.Request(pid, &CallPrimaryService{
		ServiceName: def.CrossLadder,
		Message:     &sspb.CrossGetLadderInfoReq{},
	}).AwaitTimeout(time.Second)
	if err != nil {
		t.Fatalf("CallPrimaryService 失败: %v", err)
	}
	if stub.lastNode != (Node{ServerID: 1, NodeID: 1}) || stub.lastTarget != def.CrossLadder {
		t.Fatalf("主节点路由错误: node=%+v target=%s", stub.lastNode, stub.lastTarget)
	}
	if val.(*sspb.CrossGetLadderInfoAck).GetCode() != pb_common.ErrCode_OK {
		t.Fatalf("响应错误: %+v", val)
	}
}

// TestCrossClientRoutingAndBatchPush 验证 Game 侧 CrossClient 的生命周期门禁、玩法服务选点、底层房间直连与批量推送分发。
func TestCrossClientRoutingAndBatchPush(t *testing.T) {
	stub := &stubTransport{
		pickedNode: Node{ServerID: 1, NodeID: 3},
		replyValue: &sspb.CrossEnterMultiRealmAck{Code: pb_common.ErrCode_OK},
	}
	client := New(stub, stub, 1, 1)
	pid := tree.SpawnOne(client)
	t.Cleanup(func() { tree.Stop(pid) })

	// 开服前调用应返回 ErrUnavailable。
	_, err := tree.Request(pid, &CallService{
		ServiceName: def.CrossMultiRealm,
		Message:     &sspb.CrossEnterMultiRealmReq{RealmId: "bamboo", Mode: pb_room.RoomMode_ROOM_MODE_SOLO},
	}).AwaitTimeout(time.Second)
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("未开服时应当返回 ErrUnavailable，实际 err=%v", err)
	}

	if _, err := tree.Request(pid, gameevent.NewServerOpened()).AwaitTimeout(time.Second); err != nil {
		t.Fatalf("发送开服事件失败: %v", err)
	}

	// 验证请求具体跨服玩法服务（CROSS_MULTIREALM）选点与回包。
	val, err := tree.Request(pid, &CallService{
		ServiceName: def.CrossMultiRealm,
		Message:     &sspb.CrossEnterMultiRealmReq{RealmId: "bamboo", Mode: pb_room.RoomMode_ROOM_MODE_SOLO},
	}).AwaitTimeout(time.Second)
	if err != nil {
		t.Fatalf("CallService 失败: %v", err)
	}
	if stub.lastNode != (Node{ServerID: 1, NodeID: 3}) || stub.lastTarget != def.CrossMultiRealm {
		t.Fatalf("CallService 路由目标不匹配: node=%+v target=%s", stub.lastNode, stub.lastTarget)
	}
	if val.(*sspb.CrossEnterMultiRealmAck).GetCode() != pb_common.ErrCode_OK {
		t.Fatalf("CallService 响应结果错误: %+v", val)
	}

	// 验证 CallRoom 从房间编号直接解析目标节点并拼装底层房间 Actor 注册名。
	roomID := def.CrossRoomID(2, 4, uuid.NewString())
	stub.replyValue = &sspb.CrossStartRoomAck{Code: pb_common.ErrCode_OK}
	_, err = tree.Request(pid, &CallRoom{
		RoomID:      roomID,
		ActorPrefix: def.CrossRoomActorPrefix,
		Message:     &sspb.CrossStartRoomReq{RoomId: roomID},
	}).AwaitTimeout(time.Second)
	if err != nil {
		t.Fatalf("CallRoom 失败: %v", err)
	}
	if stub.lastNode != (Node{ServerID: 2, NodeID: 4}) || stub.lastTarget != def.CrossRoomActorName(roomID) {
		t.Fatalf("CallRoom 直达节点或 Actor 名错误: node=%+v target=%s", stub.lastNode, stub.lastTarget)
	}

	// 验证 CrossPushBatchNtf 解码并直推本服在线会话代理。
	agent := &fakeSessionAgent{uid: 9527, received: make(chan proto.Message, 1)}
	agentPID := tree.SpawnOne(agent)
	t.Cleanup(func() { tree.Stop(agentPID) })

	ntf := &pb_room.RoomNtf{
		Room: &pb_room.RoomSnapshot{RoomId: roomID, Mode: pb_room.RoomMode_ROOM_MODE_TEAM, StageId: "bamboo"},
	}
	raw, err := codec.ProtoCodec.Marshal(ntf)
	if err != nil {
		t.Fatalf("编码测试推送失败: %v", err)
	}
	tree.Send(pid, &sspb.CrossPushBatchNtf{Uids: []uint64{9527, 9999}, Msg: raw})

	select {
	case got := <-agent.received:
		roomNtf, ok := got.(*pb_room.RoomNtf)
		if !ok || roomNtf.GetRoom().GetRoomId() != roomID {
			t.Fatalf("在线会话收到的跨服推送内容错误: %+v", got)
		}
	case <-time.After(time.Second):
		t.Fatal("超时未收到 CrossClient 分发给在线会话代理的通知")
	}

	// 关服后应拒绝新跨服调用。
	if _, err := tree.Request(pid, gameevent.NewServerClosing()).AwaitTimeout(time.Second); err != nil {
		t.Fatalf("发送关服事件失败: %v", err)
	}
	_, err = tree.Request(pid, &CallRoom{
		RoomID:      roomID,
		ActorPrefix: def.CrossRoomActorPrefix,
		Message:     &sspb.CrossStartRoomReq{RoomId: roomID},
	}).AwaitTimeout(time.Second)
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("关服后调用应当返回 ErrUnavailable，实际 err=%v", err)
	}
}
