package asset

import (
	"github.com/gogu-x/gogs/game/play/internal/player/equipment"
	"github.com/gogu-x/gogs/ipb"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
	"github.com/gogu-x/tree/tlog"
)

// TradePlayer 提供资产交易需要的玩家内存数据，避免资产模块依赖玩家聚合包。
type TradePlayer interface {
	GetUID() uint64
	GetAssetMgr() *Mgr
	SetAssetMgr(*Mgr)
	GetEquipmentMgr() *equipment.Mgr
	MarkDirty()
}

// ApplyAssetTrade 先检查消耗，再统一扣费和发放普通道具、装备；失败不修改资产。
func ApplyAssetTrade(p TradePlayer, tx *ipb.ActvAssetTrade) (code pb_common.ErrCode) {
	defer func() {
		if p != nil {
			tlog.Log.Info("[asset/ApplyAssetTrade] 资产交易处理完成, pid=%v, actv=%v, sequence=%v, code=%v",
				p.GetUID(), tx.GetActvID(), tx.GetSequence(), code)
		}
	}()
	if p == nil || tx == nil || tx.GetUID() != p.GetUID() || tx.GetActvID() <= 0 || tx.GetSequence() == 0 {
		return pb_common.ErrCode_PARAM
	}
	costID, costCount := tx.GetCostID(), tx.GetCostCount()
	if costCount < 0 || costID < 0 || (costID == 0) != (costCount == 0) || len(tx.GetRewards()) == 0 {
		return pb_common.ErrCode_PARAM
	}
	costs := make(map[uint64]int64)
	if costCount > 0 {
		costs[uint64(costID)] = costCount
	}
	assets := p.GetAssetMgr()
	if !assets.CheckCosts(costs) {
		return pb_common.ErrCode_PARAM
	}
	batch := newRewardBatch()
	for _, r := range tx.GetRewards() {
		if r == nil {
			return pb_common.ErrCode_PARAM
		}
		if code := batch.collect(r.GetType(), r.GetID(), r.GetCount()); code != pb_common.ErrCode_OK {
			return code
		}
	}
	rewards, items := batch.normal, batch.items
	mgr := p.GetEquipmentMgr()
	if len(items) > 0 && mgr == nil {
		return pb_common.ErrCode_CONFIG_UNAVAILABLE
	}
	if assets == nil {
		assets = &Mgr{}
	}
	before := make(map[uint64]int64, len(costs)+len(rewards))
	for id := range costs {
		before[id] = assets.Get(id)
	}
	for id := range rewards {
		before[id] = assets.Get(id)
	}
	if !assets.Exchange(costs, rewards) {
		return pb_common.ErrCode_PARAM
	}
	p.SetAssetMgr(assets)
	for _, item := range items {
		mgr.AddItem(item)
	}
	p.MarkDirty()
	after := make(map[uint64]int64, len(before))
	for id := range before {
		after[id] = assets.Get(id)
	}
	tlog.Log.Info("[asset/ApplyAssetTrade] 资产交易已生效, before=%v, after=%v, equipmentAdded=%v, pid=%v",
		before, after, len(items), p.GetUID())
	return pb_common.ErrCode_OK
}
