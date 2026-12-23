package kit

import (
	"errors"
	"fmt"

	"github.com/gogu-x/gogs/def"
	"github.com/gogu-x/gogs/natsrpc"
	"github.com/gogu-x/gogs/pb/sspb"
	"github.com/gogu-x/tree/codec"
	"google.golang.org/protobuf/proto"
)

// Notifier 定义 Cross 向指定 Game 节点批量推送客户端协议消息的抽象接口。
type Notifier interface {
	PushBatch(source Source, uids []uint64, payload []byte) error
}

// NotifyFunc 允许使用普通函数实现 Notifier 接口（便于单元测试替身注入）。
type NotifyFunc func(source Source, uids []uint64, payload []byte) error

// PushBatch 调用底层函数向目标 Game 节点投递批量推送。
func (f NotifyFunc) PushBatch(source Source, uids []uint64, payload []byte) error {
	return f(source, uids, payload)
}

// NewNATSNotifier 创建默认通过 NATS 发往目标 Game 进程 CROSS_CLIENT 的通知器。
func NewNATSNotifier() Notifier {
	return NotifyFunc(func(source Source, uids []uint64, payload []byte) error {
		if !source.Valid() || len(uids) == 0 || len(payload) == 0 {
			return nil
		}
		batch := &sspb.CrossPushBatchNtf{
			Uids: uids,
			Msg:  payload,
		}
		return natsrpc.Cast(natsrpc.Game, def.CrossClient, source.ServerID, source.NodeID, batch)
	})
}

// Broadcast 将同一条客户端通知序列化一次，并按归属 Game 节点聚合后批量投递。
func Broadcast(notifier Notifier, endpoints []Endpoint, msg proto.Message) error {
	if notifier == nil || len(endpoints) == 0 || msg == nil {
		return nil
	}
	payload, err := codec.ProtoCodec.Marshal(msg)
	if err != nil {
		return fmt.Errorf("cross kit: marshal broadcast %T: %w", msg, err)
	}
	var sources []Source
	grouped := make(map[Source][]uint64)
	seen := make(map[Endpoint]struct{}, len(endpoints))
	for _, ep := range endpoints {
		if ep.UID == 0 || !ep.Source.Valid() {
			continue
		}
		if _, dup := seen[ep]; dup {
			continue
		}
		seen[ep] = struct{}{}
		if _, exists := grouped[ep.Source]; !exists {
			sources = append(sources, ep.Source)
		}
		grouped[ep.Source] = append(grouped[ep.Source], ep.UID)
	}
	var joinedErr error
	for _, src := range sources {
		if err := notifier.PushBatch(src, grouped[src], payload); err != nil {
			joinedErr = errors.Join(joinedErr, err)
		}
	}
	return joinedErr
}
