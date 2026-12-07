package asset

import (
	"sort"

	"github.com/gogu-x/gogs/pb/cspb/pb_common"
)

// PackChanges 打包上次推送后发生变化的资源余额并清空变化记录，没有变化时返回 nil。
func (m *Mgr) PackChanges() *pb_common.AssetsNtf {
	if m == nil || len(m.changed) == 0 {
		return nil
	}
	ids := make([]uint64, 0, len(m.changed))
	for id := range m.changed {
		ids = append(ids, id)
	}
	m.changed = nil
	return packBalances(m, ids)
}

// PackAll 打包全部资源余额并清空变化记录，用于登录时下发全量数据。
func (m *Mgr) PackAll() *pb_common.AssetsNtf {
	if m == nil {
		return &pb_common.AssetsNtf{}
	}
	ids := make([]uint64, 0, len(m.Assets))
	for id := range m.Assets {
		ids = append(ids, id)
	}
	m.changed = nil
	return packBalances(m, ids)
}

// packBalances 按资源编号升序组装指定资源的余额通知。
func packBalances(m *Mgr, ids []uint64) *pb_common.AssetsNtf {
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	message := &pb_common.AssetsNtf{Assets: make([]*pb_common.AssetBalance, 0, len(ids))}
	for _, id := range ids {
		message.Assets = append(message.Assets, &pb_common.AssetBalance{Id: id, Count: m.Get(id)})
	}
	return message
}
