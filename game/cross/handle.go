package cross

import (
	"fmt"
	"sort"

	"github.com/gogu-x/gogs/def"
	gameevent "github.com/gogu-x/gogs/game/event"
	"github.com/gogu-x/gogs/ipb"
	"github.com/gogu-x/gogs/pb/sspb"
	"github.com/gogu-x/tree"
	"github.com/gogu-x/tree/codec"
	"github.com/gogu-x/tree/tlog"
	"google.golang.org/protobuf/proto"
)

// registerMessages 注册跨服客户端支持的生命周期事件、跨服调用请求及跨服批量推送通知。
func (c *Client) registerMessages() {
	tree.RegisterFunc(&c.router, (*sspb.Event)(nil), c.handleEvent)
	tree.RegisterFunc(&c.router, (*CallService)(nil), c.callService)
	tree.RegisterFunc(&c.router, (*CallPrimaryService)(nil), c.callPrimaryService)
	tree.RegisterFunc(&c.router, (*CallAllServices)(nil), c.callAllServices)
	tree.RegisterFunc(&c.router, (*CallRoom)(nil), c.callRoom)
	tree.RegisterFunc(&c.router, (*sspb.CrossPushBatchNtf)(nil), c.pushBatch)

	c.router.SetFallback(func(ctx tree.Context, msg interface{}) {
		ctx.Response(nil, fmt.Errorf("cross client: unsupported message %T", msg))
	})
}

// handleEvent 处理游戏服开服与关服通知。
func (c *Client) handleEvent(ctx tree.Context, m *sspb.Event) {
	if gameevent.IsServerOpened(m) {
		c.serverOpened = true
		c.serverClosing = false
		if tlog.Log != nil {
			tlog.Log.Info("[cross/Client.handleEvent] 跨服客户端已处理开服事件")
		}
		ctx.Response(nil, nil)
		return
	}
	if !gameevent.IsServerClosing(m) {
		err := fmt.Errorf("unsupported cross client event %q", m.GetName())
		if tlog.Log != nil {
			tlog.Log.Error("[cross/Client.handleEvent] 收到不支持的事件, event=%v err=%v", m.GetName(), err)
		}
		ctx.Response(nil, err)
		return
	}
	c.serverClosing = true
	if tlog.Log != nil {
		tlog.Log.Info("[cross/Client.handleEvent] 跨服客户端已处理关服事件")
	}
	ctx.Response(nil, nil)
}

// callService 自动选取存活 Cross 节点并将请求发往指定的玩法管理服务 Actor。
func (c *Client) callService(ctx tree.Context, req *CallService) {
	if !c.serverOpened || c.serverClosing {
		ctx.Response(nil, ErrUnavailable)
		return
	}
	if req == nil || req.ServiceName == "" || req.Message == nil {
		ctx.Response(nil, ErrInvalidRequest)
		return
	}
	reply := ctx.RequestEnvelope()
	if reply == nil {
		return
	}
	node, err := c.selector.Pick()
	if err != nil {
		reply.Respond(nil, ErrUnavailable)
		return
	}
	timeout := req.Timeout
	if timeout <= 0 {
		timeout = defaultCallTimeout
	}
	if err := c.caller.Call(node, req.ServiceName, req.Message, timeout, ctx.Self(), func(_ tree.Context, value interface{}, err error) {
		reply.Respond(value, err)
	}); err != nil {
		reply.Respond(nil, err)
	}
}

// primaryNode 从全部存活 Cross 节点中按 (ServerID, NodeID) 升序确定性选取主控节点。
func (c *Client) primaryNode() (Node, error) {
	nodes, err := c.allNodes()
	if err != nil || len(nodes) == 0 {
		return Node{}, ErrUnavailable
	}
	sort.Slice(nodes, func(i, j int) bool {
		if nodes[i].ServerID != nodes[j].ServerID {
			return nodes[i].ServerID < nodes[j].ServerID
		}
		return nodes[i].NodeID < nodes[j].NodeID
	})
	return nodes[0], nil
}

// callPrimaryService 将请求确定性发往主 Cross 节点的指定玩法管理 Actor。
func (c *Client) callPrimaryService(ctx tree.Context, req *CallPrimaryService) {
	if !c.serverOpened || c.serverClosing {
		ctx.Response(nil, ErrUnavailable)
		return
	}
	if req == nil || req.ServiceName == "" || req.Message == nil {
		ctx.Response(nil, ErrInvalidRequest)
		return
	}
	reply := ctx.RequestEnvelope()
	if reply == nil {
		return
	}
	node, err := c.primaryNode()
	if err != nil {
		reply.Respond(nil, ErrUnavailable)
		return
	}
	timeout := req.Timeout
	if timeout <= 0 {
		timeout = defaultCallTimeout
	}
	if err := c.caller.Call(node, req.ServiceName, req.Message, timeout, ctx.Self(), func(_ tree.Context, value interface{}, err error) {
		reply.Respond(value, err)
	}); err != nil {
		reply.Respond(nil, err)
	}
}

// allNodes 返回当前可见的全部 Cross 节点；当选择器未实现枚举接口时回退为单次 Pick 结果。
func (c *Client) allNodes() ([]Node, error) {
	if lister, ok := c.selector.(AllNodeLister); ok {
		return lister.All()
	}
	node, err := c.selector.Pick()
	if err != nil {
		return nil, err
	}
	return []Node{node}, nil
}

// callAllServices 并发调用全部存活 Cross 节点上的玩法管理服务，收集所有成功响应切片返回调用方。
func (c *Client) callAllServices(ctx tree.Context, req *CallAllServices) {
	if !c.serverOpened || c.serverClosing {
		ctx.Response(nil, ErrUnavailable)
		return
	}
	if req == nil || req.ServiceName == "" || req.Message == nil {
		ctx.Response(nil, ErrInvalidRequest)
		return
	}
	reply := ctx.RequestEnvelope()
	if reply == nil {
		return
	}
	nodes, err := c.allNodes()
	if err != nil || len(nodes) == 0 {
		reply.Respond(nil, ErrUnavailable)
		return
	}
	timeout := req.Timeout
	if timeout <= 0 {
		timeout = defaultCallTimeout
	}
	remaining := len(nodes)
	results := make([]interface{}, 0, len(nodes))
	var lastErr error
	finishOne := func(val interface{}, callErr error) {
		if callErr != nil {
			lastErr = callErr
		} else if val != nil {
			results = append(results, val)
		}
		remaining--
		if remaining == 0 {
			if len(results) == 0 && lastErr != nil {
				reply.Respond(nil, lastErr)
				return
			}
			reply.Respond(results, nil)
		}
	}
	for _, node := range nodes {
		if callErr := c.caller.Call(node, req.ServiceName, req.Message, timeout, ctx.Self(), func(_ tree.Context, value interface{}, cbErr error) {
			finishOne(value, cbErr)
		}); callErr != nil {
			finishOne(nil, callErr)
		}
	}
}

// callRoom 从房间编号提取目标 Cross 节点并直连对应的房间实例 Actor。
func (c *Client) callRoom(ctx tree.Context, req *CallRoom) {
	if !c.serverOpened || c.serverClosing {
		ctx.Response(nil, ErrUnavailable)
		return
	}
	if req == nil || req.Message == nil {
		ctx.Response(nil, ErrInvalidRequest)
		return
	}
	serverID, nodeID, ok := def.CrossRoomRoute(req.RoomID)
	if !ok {
		ctx.Response(nil, ErrInvalidRequest)
		return
	}
	target := req.ActorName
	if target == "" {
		if req.ActorPrefix == "" {
			ctx.Response(nil, ErrInvalidRequest)
			return
		}
		target = req.ActorPrefix + req.RoomID
	}
	reply := ctx.RequestEnvelope()
	if reply == nil {
		return
	}
	timeout := req.Timeout
	if timeout <= 0 {
		timeout = defaultCallTimeout
	}
	node := Node{ServerID: serverID, NodeID: nodeID}
	if err := c.caller.Call(node, target, req.Message, timeout, ctx.Self(), func(_ tree.Context, value interface{}, err error) {
		reply.Respond(value, err)
	}); err != nil {
		reply.Respond(nil, err)
	}
}

// pushBatch 解码来自 Cross 的批量通知一次，并非阻塞分发给本服当前在线的玩家会话代理。
func (c *Client) pushBatch(ctx tree.Context, msg *sspb.CrossPushBatchNtf) {
	if msg == nil || len(msg.GetUids()) == 0 || len(msg.GetMsg()) == 0 {
		return
	}
	decoded, err := codec.ProtoCodec.Unmarshal(msg.GetMsg())
	if err != nil {
		if tlog.Log != nil {
			tlog.Log.Warn("[cross/Client.pushBatch] 解码跨服推送消息失败, err=%v", err)
		}
		return
	}
	payload, ok := decoded.(proto.Message)
	if !ok || payload == nil {
		return
	}
	for _, uid := range msg.GetUids() {
		if uid != 0 {
			ipb.NotifyCurrentSession(ctx, uid, payload)
		}
	}
}
