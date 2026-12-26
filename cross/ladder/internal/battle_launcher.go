package internal

import (
	"fmt"
	"strconv"
	"time"

	"github.com/gogu-x/gogs/cross/kit"
	"github.com/gogu-x/gogs/def"
	"github.com/gogu-x/gogs/natsrpc"
	"github.com/gogu-x/gogs/pb/cspb/pb_battle"
	"github.com/gogu-x/gogs/pb/sspb"
	"github.com/gogu-x/tree"
	"github.com/gogu-x/tree/cluster"
)

// BattleNode 标识选定的目标 Battle 进程节点。
type BattleNode struct {
	ServerID int // 目标 Battle 节点所属区服 ID。
	NodeID   int // 目标 Battle 节点编号。
}

// BattleLauncher 抽象 Cross 发起 PVP 战斗及通知双方 Game 预登记的传输能力（便于单测注入替身）。
type BattleLauncher interface {
	// CreatePVPBattle 选取可用 Battle 节点并异步发起 PVP 战斗创建请求。
	CreatePVPBattle(
		callerPID tree.PID,
		req *pb_battle.StartBattleReq,
		cb func(ctx tree.Context, battleID string, node BattleNode, err error),
	) error
	// NotifyPrepared 向参战玩家归属 Game 的 BATTLE_CLIENT 下发 PVP 预登记通知。
	NotifyPrepared(source kit.Source, msg *sspb.CrossLadderBattlePreparedNtf) error
}

// NATSBattleLauncher 是默认生产实现：通过 etcd 轮询 Battle 节点，经 NATS 创建 PVP 战斗并下发预登记通知。
type NATSBattleLauncher struct {
	next uint64 // 轮询选取 Battle 节点的递增游标。
}

// pickNode 从 etcd 服务发现列表中轮询返回一个健康的 Battle 节点地址。
func (l *NATSBattleLauncher) pickNode() (BattleNode, error) {
	instances, err := cluster.GetAllServices(def.ServiceBattle)
	if err != nil {
		return BattleNode{}, err
	}
	if len(instances) == 0 {
		return BattleNode{}, fmt.Errorf("cross ladder: no battle service nodes")
	}
	inst := instances[l.next%uint64(len(instances))]
	l.next++
	serverID, err := strconv.Atoi(inst.ServerID)
	if err != nil {
		return BattleNode{}, fmt.Errorf("cross ladder: invalid battle server id %q", inst.ServerID)
	}
	nodeID, err := strconv.Atoi(inst.NodeID)
	if err != nil {
		return BattleNode{}, fmt.Errorf("cross ladder: invalid battle node id %q", inst.NodeID)
	}
	return BattleNode{ServerID: serverID, NodeID: nodeID}, nil
}

// CreatePVPBattle 通过 NATS 向选定的 Battle 管理器发起 PVP 建战请求，并在回调中返回战斗编号与节点。
func (l *NATSBattleLauncher) CreatePVPBattle(
	callerPID tree.PID,
	req *pb_battle.StartBattleReq,
	cb func(ctx tree.Context, battleID string, node BattleNode, err error),
) error {
	node, err := l.pickNode()
	if err != nil {
		return err
	}
	return natsrpc.CallWithTimeout(
		natsrpc.Cross,
		natsrpc.Battle,
		def.CrossLadder,
		def.BattleService,
		node.ServerID,
		node.NodeID,
		req,
		callerPID,
		5*time.Second,
		func(ctx tree.Context, value interface{}, callErr error) {
			if callErr != nil {
				cb(ctx, "", BattleNode{}, callErr)
				return
			}
			ack, ok := value.(*pb_battle.StartBattleAck)
			if !ok || ack == nil || ack.GetBattleId() == "" {
				cb(ctx, "", BattleNode{}, fmt.Errorf("cross ladder: invalid StartBattleAck %T", value))
				return
			}
			cb(ctx, ack.GetBattleId(), node, nil)
		},
	)
}

// NotifyPrepared 通过 NATS 单向投递天梯 PVP 预登记消息给指定 Game 节点的 BATTLE_CLIENT。
func (l *NATSBattleLauncher) NotifyPrepared(source kit.Source, msg *sspb.CrossLadderBattlePreparedNtf) error {
	if !source.Valid() || msg == nil {
		return nil
	}
	return natsrpc.Cast(natsrpc.Game, def.BattleClient, source.ServerID, source.NodeID, msg)
}
