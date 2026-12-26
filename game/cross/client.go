package cross

import (
	"fmt"
	"strconv"
	"time"

	"github.com/gogu-x/gogs/def"
	"github.com/gogu-x/gogs/natsrpc"
	"github.com/gogu-x/tree"
	"github.com/gogu-x/tree/cluster"
	"google.golang.org/protobuf/proto"
)

const (
	defaultCallTimeout = 3 * time.Second
)

// Node 标识一个已注册的 Cross 服务节点。
type Node struct {
	ServerID int
	NodeID   int
}

// NodeSelector 定义从服务发现选取目标 Cross 节点的策略接口。
type NodeSelector interface {
	Pick() (Node, error)
}

// AllNodeLister 定义枚举当前所有存活 Cross 节点的可选扩展接口（如跨节点聚合查询公开房间或解析短房间码）。
type AllNodeLister interface {
	All() ([]Node, error)
}

// Caller 定义向指定 Cross 节点的命名 Actor 发起异步 RPC 的传输接口。
type Caller interface {
	Call(node Node, targetActor string, msg proto.Message, timeout time.Duration, callerPID tree.PID, cb func(tree.Context, interface{}, error)) error
}

// CallService 请求 CrossClient 自动选取存活 Cross 节点并调用对应的玩法管理服务 Actor。
type CallService struct {
	ServiceName string
	Message     proto.Message
	Timeout     time.Duration
}

// CallPrimaryService 请求 CrossClient 确定性选取全局主 Cross 节点（按 ServerID/NodeID 最小序），
// 用于天梯赛等需要全局一致匹配池与排行榜的有状态跨服玩法。
type CallPrimaryService struct {
	ServiceName string        // 目标 Cross 进程内的玩法管理 Actor 注册名。
	Message     proto.Message // 发送给目标跨服玩法服务的内部协议请求体。
	Timeout     time.Duration // 本次跨服 RPC 超时时长，<=0 时采用默认超时。
}

// CallAllServices 请求 CrossClient 向当前全部存活 Cross 节点并发调用指定玩法管理服务 Actor 并汇总响应。
type CallAllServices struct {
	ServiceName string
	Message     proto.Message
	Timeout     time.Duration
}

// CallRoom 请求 CrossClient 按自路由房间编号直连对应的房间实例 Actor。
type CallRoom struct {
	RoomID      string
	ActorPrefix string
	ActorName   string
	Message     proto.Message
	Timeout     time.Duration
}

// Client 是 Game 进程内的通用跨服通信代理 Actor，负责跨服 RPC 路由与跨服批量通知分发。
type Client struct {
	router        tree.Router
	selector      NodeSelector
	caller        Caller
	gameServerID  int
	gameNodeID    int
	serverOpened  bool
	serverClosing bool
}

// New 创建 Game 侧跨服客户端 Actor，默认使用 etcd 轮询选点并通过 NATS 通信。
func New(selector NodeSelector, caller Caller, gameServerID, gameNodeID int) *Client {
	if selector == nil {
		selector = &ClusterSelector{}
	}
	if caller == nil {
		caller = NATSCaller{}
	}
	return &Client{
		selector:     selector,
		caller:       caller,
		gameServerID: gameServerID,
		gameNodeID:   gameNodeID,
	}
}

// Name 返回跨服客户端的 Actor 注册名称。
func (c *Client) Name() string {
	return def.CrossClient
}

// MailboxSize 返回接收全服跨服消息的邮箱容量。
func (c *Client) MailboxSize() int {
	return 1000000
}

// OnInit 在接收业务消息前注册全部消息路由。
func (c *Client) OnInit(_ tree.Context) {
	c.registerMessages()
}

// OnStop 响应 Actor 停止回调。
func (c *Client) OnStop(_ tree.Context) {}

// HandleMessage 将收到的邮箱消息交给已注册的类型路由分发。
func (c *Client) HandleMessage(ctx tree.Context, msg interface{}) {
	c.router.Route(ctx, msg)
}

// ClusterSelector 从 etcd 服务注册表轮询存活的 Cross 节点。
type ClusterSelector struct {
	next uint64
}

// Pick 轮询已登记的 Cross 服务实例并返回目标节点地址。
func (s *ClusterSelector) Pick() (Node, error) {
	instances, err := cluster.GetAllServices(def.ServiceCross)
	if err != nil {
		return Node{}, err
	}
	if len(instances) == 0 {
		return Node{}, fmt.Errorf("%w: no cross service nodes", ErrUnavailable)
	}
	instance := instances[s.next%uint64(len(instances))]
	s.next++
	serverID, err := strconv.Atoi(instance.ServerID)
	if err != nil {
		return Node{}, fmt.Errorf("cross client: invalid server id %q", instance.ServerID)
	}
	nodeID, err := strconv.Atoi(instance.NodeID)
	if err != nil {
		return Node{}, fmt.Errorf("cross client: invalid node id %q", instance.NodeID)
	}
	return Node{ServerID: serverID, NodeID: nodeID}, nil
}

// All 返回当前服务发现中登记的全部 Cross 节点列表。
func (s *ClusterSelector) All() ([]Node, error) {
	instances, err := cluster.GetAllServices(def.ServiceCross)
	if err != nil {
		return nil, err
	}
	if len(instances) == 0 {
		return nil, fmt.Errorf("%w: no cross service nodes", ErrUnavailable)
	}
	nodes := make([]Node, 0, len(instances))
	for _, instance := range instances {
		serverID, err1 := strconv.Atoi(instance.ServerID)
		nodeID, err2 := strconv.Atoi(instance.NodeID)
		if err1 == nil && err2 == nil && serverID > 0 && nodeID > 0 {
			nodes = append(nodes, Node{ServerID: serverID, NodeID: nodeID})
		}
	}
	if len(nodes) == 0 {
		return nil, fmt.Errorf("%w: no valid cross service nodes", ErrUnavailable)
	}
	return nodes, nil
}

// NATSCaller 使用 natsrpc 向目标 Cross 节点发起带超时的异步调用。
type NATSCaller struct{}

// Call 将跨服请求发往指定 Cross 节点上的目标 Actor，回调在 callerPID 邮箱内执行。
func (NATSCaller) Call(node Node, targetActor string, msg proto.Message, timeout time.Duration, callerPID tree.PID, cb func(tree.Context, interface{}, error)) error {
	if timeout <= 0 {
		timeout = defaultCallTimeout
	}
	return natsrpc.CallWithTimeout(
		natsrpc.Game,
		natsrpc.Cross,
		def.CrossClient,
		targetActor,
		node.ServerID,
		node.NodeID,
		msg,
		callerPID,
		timeout,
		cb,
	)
}
