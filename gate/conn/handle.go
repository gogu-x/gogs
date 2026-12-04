package conn

import (
	"github.com/gogu-x/gogs/pb/cspb/pb_auth"
	"github.com/gogu-x/gogs/pb/cspb/pb_gateway"
	"github.com/gogu-x/tree"
	"github.com/gogu-x/tree/codec"
)

// initHook 注册由网关直接处理的消息。
func initHook(c *Conn) {
	c.RegHookHandle((*pb_gateway.HeartbeatReq)(nil), c.onHeartbeat)
	c.RegHookHandle((*pb_gateway.LoginReq)(nil), c.onLogin)
	c.RegHookHandle((*pb_gateway.RegisterReq)(nil), c.onRegister)
	c.RegHookHandle((*pb_gateway.GetServerListReq)(nil), c.onGetServerList)

	c.registerGameHook((*pb_auth.LoginGameAck)(nil), c.LoginAck)
	if c.codec == codec.JsonCodec {
		c.registerGameHook((*pb_gateway.HeartbeatAck)(nil), c.onHeartbeatAck)
	}
}

// onHeartbeat 登录前在网关保活，登录后交由当前区服回传权威时间。
func (c *Conn) onHeartbeat(ctx tree.Context, req interface{}) {
	if c.GetState() == StateAuthed {
		c.sendGameSteam(ctx, req)
		return
	}
	c.WriteWsMsg(&pb_gateway.HeartbeatAck{})
}

// onHeartbeatAck 按客户端协商的 JSON 编码转发区服心跳。
func (c *Conn) onHeartbeatAck(_ tree.Context, msg interface{}) {
	c.WriteWsMsg(msg.(*pb_gateway.HeartbeatAck))
}
