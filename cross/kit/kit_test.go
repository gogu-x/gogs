package kit

import (
	"slices"
	"testing"

	_ "github.com/gogu-x/gogs/pb"
	"github.com/gogu-x/gogs/pb/cspb/pb_room"
	"github.com/gogu-x/tree/codec"
)

type batchCall struct {
	source  Source
	uids    []uint64
	payload []byte
}

// TestBroadcastGroupsBySource 验证跨服广播仅序列化一次并按归属 Game 节点合并推送去重。
func TestBroadcastGroupsBySource(t *testing.T) {
	var calls []batchCall
	notifier := NotifyFunc(func(source Source, uids []uint64, payload []byte) error {
		calls = append(calls, batchCall{source: source, uids: slices.Clone(uids), payload: slices.Clone(payload)})
		return nil
	})
	ntf := &pb_room.RoomNtf{
		Room: &pb_room.RoomSnapshot{RoomId: "1:1:test", StageId: "stage-1"},
	}
	endpoints := []Endpoint{
		{UID: 101, Source: Source{ServerID: 1, NodeID: 1}},
		{UID: 102, Source: Source{ServerID: 1, NodeID: 1}},
		{UID: 101, Source: Source{ServerID: 1, NodeID: 1}}, // 重复端点应自动去重
		{UID: 201, Source: Source{ServerID: 2, NodeID: 1}},
	}
	if err := Broadcast(notifier, endpoints, ntf); err != nil {
		t.Fatalf("跨服广播失败: %v", err)
	}
	if len(calls) != 2 {
		t.Fatalf("期望按两个归属服节点发送 2 批推送，实际 %d 批", len(calls))
	}
	if calls[0].source != (Source{ServerID: 1, NodeID: 1}) || !slices.Equal(calls[0].uids, []uint64{101, 102}) {
		t.Fatalf("第一批归属服聚合结果错误: %+v", calls[0])
	}
	if calls[1].source != (Source{ServerID: 2, NodeID: 1}) || !slices.Equal(calls[1].uids, []uint64{201}) {
		t.Fatalf("第二批归属服聚合结果错误: %+v", calls[1])
	}
	decoded, err := codec.ProtoCodec.Unmarshal(calls[0].payload)
	if err != nil {
		t.Fatalf("反序列化广播载荷失败: %v", err)
	}
	got, ok := decoded.(*pb_room.RoomNtf)
	if !ok || got.GetRoom().GetRoomId() != "1:1:test" {
		t.Fatalf("广播载荷解码内容不匹配: %+v", decoded)
	}
}
