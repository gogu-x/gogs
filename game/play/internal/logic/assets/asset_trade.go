package assets

import (
	"github.com/gogu-x/gogs/game/play/internal/player"
	"github.com/gogu-x/gogs/ipb"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
	"github.com/gogu-x/tree/tlog"
)

// ApplyAssetTrade 先检查消耗，再统一扣费和发放奖励；失败不修改资产。
func ApplyAssetTrade(p *player.Player, tx *ipb.ActvAssetTrade) (code pb_common.ErrCode) {
	defer func() {
		if p != nil {
			tlog.Log.Info("[assets/ApplyAssetTrade] 资产交易处理完成, pid=%v, actv=%v, sequence=%v, code=%v",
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
	// 无扣费的单条奖励使用活动确定的类型，沿用活动快照，避免重新查 ItemCfg。
	if costCount == 0 && len(tx.GetRewards()) == 1 {
		r := tx.GetRewards()[0]
		code = addByType(p, r.GetType(), r.GetID(), r.GetCount())
	} else {
		code = settleTrade(p, tx)
	}
	if code == pb_common.ErrCode_EQUIPMENT_UNAVAILABLE {
		return pb_common.ErrCode_CONFIG_UNAVAILABLE
	}
	return code
}

// settleTrade 在扣费或发放多条奖励前校验全部资源，保证整笔交易同时生效。
func settleTrade(p *player.Player, tx *ipb.ActvAssetTrade) pb_common.ErrCode {
	var costs map[uint64]int64
	costID, costCount := tx.GetCostID(), tx.GetCostCount()
	if costCount > 0 {
		costs = map[uint64]int64{uint64(costID): costCount}
	}
	assets := p.GetAssetMgr()
	if !assets.CheckCosts(costs) {
		return pb_common.ErrCode_PARAM
	}
	var batch rewardBatch
	for _, r := range tx.GetRewards() {
		if r == nil {
			return pb_common.ErrCode_PARAM
		}
		if code := batch.collect(r.GetType(), r.GetID(), r.GetCount()); code != pb_common.ErrCode_OK {
			return code
		}
	}
	return batch.apply(p, costs)
}
