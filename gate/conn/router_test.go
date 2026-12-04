package conn

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	_ "github.com/gogu-x/gogs/pb"
	"github.com/gogu-x/gogs/pb/cspb/pb_auth"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
	"github.com/gogu-x/gogs/pb/cspb/pb_equipment"
	"github.com/gogu-x/gogs/pb/cspb/pb_gateway"
	"github.com/gogu-x/tree"
	"github.com/gogu-x/tree/codec"
	"github.com/gorilla/websocket"
)

// dialTestSocket 返回网关侧 WebSocket 连接，以及读取客户端收到消息的通道。
func dialTestSocket(t *testing.T) (*websocket.Conn, <-chan []byte) {
	t.Helper()
	serverSide := make(chan *websocket.Conn, 1)
	upgrader := websocket.Upgrader{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		serverSide <- c
	}))
	t.Cleanup(srv.Close)
	client, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { client.Close() })
	received := make(chan []byte, 4)
	go func() {
		for {
			_, data, err := client.ReadMessage()
			if err != nil {
				return
			}
			received <- data
		}
	}()
	gateSide := <-serverSide
	t.Cleanup(func() { gateSide.Close() })
	return gateSide, received
}

func encode(t *testing.T, msg interface{}) []byte {
	t.Helper()
	data, err := codec.ProtoCodec.Marshal(msg)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// TestHeartbeatBeforeLogin 验证登录前心跳由网关直接应答且不携带其他区服的时间。
func TestHeartbeatBeforeLogin(t *testing.T) {
	ws, received := dialTestSocket(t)
	c := New(1, ws, codec.ProtoCodec)
	initHook(c)
	req := &WsMsg{Data: encode(t, &pb_gateway.HeartbeatReq{})}
	ack := encode(t, &pb_gateway.HeartbeatAck{})
	for _, state := range []connState{StateAnon, StateRegIng, StateLoggIng} {
		c.state = state
		c.onWsMsg(nil, req)
		select {
		case got := <-received:
			if !bytes.Equal(got, ack) {
				t.Fatalf("状态 %v 心跳回包错误: %x", state, got)
			}
		case <-time.After(time.Second):
			t.Fatalf("状态 %v 未收到心跳回包", state)
		}
	}
}

// TestOnFrameForwardsRawBytesAndKeepsHooks 验证普通下行消息原样转发，钩子消息仍由钩子处理且不转发。
func TestOnFrameForwardsRawBytesAndKeepsHooks(t *testing.T) {
	ws, received := dialTestSocket(t)
	c := New(1, ws, codec.ProtoCodec)
	var hooked interface{}
	c.registerGameHook((*pb_auth.LoginGameAck)(nil), func(_ tree.Context, msg interface{}) { hooked = msg })

	plain := encode(t, &pb_equipment.GetRoleEquipmentAck{})
	c.onFrame(nil, &pb_gateway.Frame{Payload: plain})
	select {
	case got := <-received:
		if !bytes.Equal(got, plain) {
			t.Fatalf("转发内容被改变: %x != %x", got, plain)
		}
	case <-time.After(time.Second):
		t.Fatal("普通消息未转发")
	}

	c.onFrame(nil, &pb_gateway.Frame{Payload: encode(t, &pb_auth.LoginGameAck{Uid: 7})})
	if ack, ok := hooked.(*pb_auth.LoginGameAck); !ok || ack.GetUid() != 7 {
		t.Fatalf("钩子未收到解码后的消息: %#v", hooked)
	}
	select {
	case got := <-received:
		t.Fatalf("钩子消息不应直接转发: %x", got)
	case <-time.After(50 * time.Millisecond):
	}

	c.onFrame(nil, &pb_gateway.Frame{Payload: []byte{1}})
	select {
	case got := <-received:
		t.Fatalf("过短的消息不应转发: %x", got)
	case <-time.After(50 * time.Millisecond):
	}
}

// heartbeatStream 记录已登录连接转发给所选 Game 的心跳。
type heartbeatStream struct {
	pb_gateway.Gateway_StreamClient
	frame *pb_gateway.Frame
}

// Send 保存网关发往测试区服的帧。
func (s *heartbeatStream) Send(frame *pb_gateway.Frame) error {
	s.frame = frame
	return nil
}

// TestSessionClockFrames 验证登录下行保留区服采样，心跳通过同一会话取新值。
func TestSessionClockFrames(t *testing.T) {
	ws, received := dialTestSocket(t)
	c := New(1, ws, codec.ProtoCodec)
	stream := &heartbeatStream{}
	c.stream = stream
	initHook(c)
	sample := &pb_common.ServerTime{UnixMs: 1796000000123, UtcOffsetMinutes: 480}
	c.onFrame(nil, &pb_gateway.Frame{Payload: encode(t, &pb_auth.LoginGameAck{Uid: 7, ServerTime: sample})})
	assertReply := func(want []byte) {
		t.Helper()
		select {
		case got := <-received:
			if !bytes.Equal(got, want) {
				t.Fatalf("区服时间回包错误: %x", got)
			}
		case <-time.After(time.Second):
			t.Fatal("未收到区服时间回包")
		}
	}
	assertReply(encode(t, &pb_gateway.LoginAck{ServerTime: sample}))
	c.onWsMsg(nil, &WsMsg{Data: encode(t, &pb_gateway.HeartbeatReq{})})
	msg, err := codec.ProtoCodec.Unmarshal(stream.frame.GetPayload())
	req, ok := msg.(*pb_gateway.HeartbeatReq)
	if err != nil || !ok || req.GetUID() != 7 {
		t.Fatalf("转发心跳错误: %v, %v", msg, err)
	}
	sample.UnixMs -= 3600000
	payload := encode(t, &pb_gateway.HeartbeatAck{ServerTime: sample})
	c.onFrame(nil, &pb_gateway.Frame{Payload: payload})
	assertReply(payload)
}
