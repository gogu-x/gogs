package battle

import (
	"testing"
	"time"

	"github.com/gogu-x/gogs/def"
	gameevent "github.com/gogu-x/gogs/game/event"
	"github.com/gogu-x/gogs/ipb"
	_ "github.com/gogu-x/gogs/pb"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
	"github.com/gogu-x/gogs/pb/sspb"
	"github.com/gogu-x/tree"
	"github.com/google/uuid"
	"google.golang.org/protobuf/proto"
)

// stubBattleSender 是单元测试用的战斗发送替身，仅记录结算确认消息。
type stubBattleSender struct {
	confirmed chan *pb.BattleResultConfirmedNtf // 捕获发回 Battle 的结算确认通道。
}

// Start 空实现战斗创建发送接口。
func (s *stubBattleSender) Start(Node, *pb.StartBattleReq) error { return nil }

// Confirm 将结算确认消息写入测试通道供断言检查。
func (s *stubBattleSender) Confirm(_ Node, msg *pb.BattleResultConfirmedNtf) error {
	s.confirmed <- msg
	return nil
}

// fakeGate 是单元测试用的伪 GameGate Actor，用于捕获投递给玩家目录的结算结构体。
type fakeGate struct {
	delivered chan *Settlement // 捕获到的玩家战斗结算通道。
}

// Name 返回网关 Actor 注册名。
func (g *fakeGate) Name() string { return def.GameGate }

// MailboxSize 返回测试网关邮箱容量。
func (g *fakeGate) MailboxSize() int { return 16 }

// OnInit 实现 Actor 初始化回调。
func (g *fakeGate) OnInit(tree.Context) {}

// OnStop 实现 Actor 停止回调。
func (g *fakeGate) OnStop(tree.Context) {}

// HandleMessage 捕获并转发 DeliverToPlayer 中的战斗结算对象。
func (g *fakeGate) HandleMessage(_ tree.Context, msg interface{}) {
	if d, ok := msg.(*ipb.DeliverToPlayer); ok {
		if s, ok := d.Payload.(*Settlement); ok {
			g.delivered <- s
		}
	}
}

// fakeSession 是单元测试用的模拟在线会话代理，捕获推向客户端的下行消息。
type fakeSession struct {
	uid uint64             // 绑定的玩家 UID。
	got chan proto.Message // 捕获到的客户端推送消息通道。
}

// Name 返回模拟会话代理注册名。
func (s *fakeSession) Name() string { return def.SessionAgentName(s.uid) }

// MailboxSize 返回模拟会话代理邮箱容量。
func (s *fakeSession) MailboxSize() int { return 16 }

// OnInit 实现 Actor 初始化回调。
func (s *fakeSession) OnInit(tree.Context) {}

// OnStop 实现 Actor 停止回调。
func (s *fakeSession) OnStop(tree.Context) {}

// HandleMessage 捕获推送给该会话的客户端协议消息。
func (s *fakeSession) HandleMessage(_ tree.Context, msg interface{}) {
	if push, ok := msg.(*ipb.PushToMsg); ok {
		if pm, ok := push.Msg.(proto.Message); ok {
			s.got <- pm
		}
	}
}

// TestLadderBattlePreparedOutOfOrderAndSettlement 验证跨服 PVP 预登记与 BattleCreatedNtf 乱序到达时的零竞态回放及结算透传 MatchID。
func TestLadderBattlePreparedOutOfOrderAndSettlement(t *testing.T) {
	gate := &fakeGate{delivered: make(chan *Settlement, 2)}
	gatePID := tree.SpawnOne(gate)
	t.Cleanup(func() { tree.Stop(gatePID) })

	sess := &fakeSession{uid: 5001, got: make(chan proto.Message, 4)}
	sessPID := tree.SpawnOne(sess)
	t.Cleanup(func() { tree.Stop(sessPID) })

	sender := &stubBattleSender{confirmed: make(chan *pb.BattleResultConfirmedNtf, 2)}
	client := New(nil, sender, 2, 1)
	pid := tree.SpawnOne(client)
	t.Cleanup(func() { tree.Stop(pid) })

	if _, err := tree.Request(pid, gameevent.NewServerOpened()).AwaitTimeout(time.Second); err != nil {
		t.Fatalf("开服事件失败: %v", err)
	}

	battleID := def.BattleRoomID(1, 3, uuid.NewString())
	matchID := "ladder-match-001"

	// 1. 故意先投递 BattleCreatedNtf（尚未收到 CrossLadderBattlePreparedNtf），此时不得推送未鉴权消息。
	tree.Send(pid, &pb.BattleCreatedNtf{
		BattleId: battleID,
		Uid:      5001,
		Controls: []*pb.BattleControl{{UnitId: "player-5001-hero"}},
	})
	select {
	case unexpected := <-sess.got:
		t.Fatalf("预登记前不应推送未鉴权的 BattleCreatedNtf: %+v", unexpected)
	case <-time.After(40 * time.Millisecond):
	}

	// 2. 随后收到 CrossLadderBattlePreparedNtf，应自动回放缓存的 BattleCreatedNtf 并置为 Running。
	tree.Send(pid, &sspb.CrossLadderBattlePreparedNtf{
		Uid:            5001,
		MatchId:        matchID,
		BattleId:       battleID,
		BattleServerId: 1,
		BattleNodeId:   3,
		BattleType:     pb.BattleType_BATTLE_TYPE_PVP,
		Team:           pb.BattleTeam_BATTLE_TEAM_DEFENDER,
	})
	select {
	case msg := <-sess.got:
		created, ok := msg.(*pb.BattleCreatedNtf)
		if !ok || created.GetBattleId() != battleID {
			t.Fatalf("回放消息类型或 battleID 错误: %+v", msg)
		}
	case <-time.After(time.Second):
		t.Fatal("预登记后未收到回放的 BattleCreatedNtf")
	}

	// 3. 终局到达时，Settlement 应携带 LadderMatchID、ElapsedMs 与 TotalActions。
	tree.Send(pid, &pb.BattleFinishedNtf{
		BattleId:     battleID,
		Uid:          5001,
		BattleType:   pb.BattleType_BATTLE_TYPE_PVP,
		Outcome:      pb.BattleOutcome_BATTLE_OUTCOME_DEFENDER_WIN,
		ElapsedMs:    12500,
		TotalActions: 9,
	})
	select {
	case st := <-gate.delivered:
		if st.LadderMatchID != matchID || st.TotalActions != 9 || st.ElapsedMs != 12500 {
			t.Fatalf("PVP 结算字段透传异常: %+v", st)
		}
	case <-time.After(time.Second):
		t.Fatal("超时未收到投递给玩家目录的 PVP Settlement")
	}
}
