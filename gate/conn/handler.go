package conn

import (
	"github.com/gogu-x/gogs/pb/cspb/pb_gateway"
	"github.com/gogu-x/tree"
	"github.com/gogu-x/tree/codec"
	"github.com/gogu-x/tree/comm"
	"github.com/gogu-x/tree/tlog"
	"github.com/gorilla/websocket"
	"google.golang.org/protobuf/proto"
)

// sendGameSteam forwards a client protobuf message through a payload-only Frame.
func (c *Conn) sendGameSteam(ctx tree.Context, inner interface{}) {
	protoMsg, ok := inner.(proto.Message)
	if !ok {
		tlog.Log.Debug("ConnActor[%d]: unsupported game message %T", c.connID, inner)
		return
	}
	codec.WriteHeader(protoMsg, codec.ReqHeader{
		UID:       c.uid,
		ServerID:  c.serverID,
		SessionID: comm.NewUUID(),
	})
	body, err := codec.ProtoCodec.Marshal(protoMsg)
	if err != nil {
		tlog.Log.Debug("ConnActor[%d]: marshal game message: %v", c.connID, err)
		return
	}
	if c.stream == nil {
		tlog.Log.Debug("ConnActor[%d]: game stream is unavailable", c.connID)
		return
	}
	if err := c.stream.Send(&pb_gateway.Frame{Payload: body}); err != nil {
		tlog.Log.Debug("ConnActor[%d]: send stream error: %v", c.connID, err)
		ctx.Stop()
	}
}

// WriteWsMsg 发送网关回包，心跳只记录失败以免刷屏。
func (c *Conn) WriteWsMsg(msg proto.Message) {
	if _, heartbeat := msg.(*pb_gateway.HeartbeatAck); !heartbeat {
		tlog.Log.Info("WriteWsMsg msg=%v", msg)
	}
	data, err := c.codec.Marshal(msg)
	if err != nil {
		tlog.Error(
			"[conn/WriteWsMsg] 回包编码失败, conn=%v, msg=%T, err=%v",
			c.Name(), msg, err,
		)
		return
	}
	if err := c.conn.WriteMessage(websocket.BinaryMessage, data); err != nil {
		tlog.Error(
			"[conn/WriteWsMsg] 写入连接失败, conn=%v, msg=%T, err=%v",
			c.Name(), msg, err,
		)
	}
}

func (c *Conn) onNodeFailover(_ tree.Context, _ interface{}) {}
