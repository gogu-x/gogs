// Package assets 管理普通资源余额，按道具类型分发奖励并结算活动交易。
package assets

import (
	"github.com/gogu-x/gogs/game/play/internal/player"
	"github.com/gogu-x/gogs/game/play/internal/player/asset"
	"github.com/gogu-x/gogs/glconf"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
	"github.com/gogu-x/tree/tlog"
)

// Get 查询普通资源余额，未持有时返回零，装备和魂玉编号不属于普通资源。
func Get(p *player.Player, id int32) (int64, pb_common.ErrCode) {
	if p == nil || id <= 0 {
		return 0, pb_common.ErrCode_PARAM
	}
	if glconf.GetItemCfgNoErr(id).GetType() != asset.ItemTypeNormal {
		return 0, pb_common.ErrCode_CONFIG_UNAVAILABLE
	}
	return p.GetAssetMgr().Get(uint64(id)), pb_common.ErrCode_OK
}

// Add 只增加普通资源余额，拒绝装备、魂玉、非正数量和余额溢出。
func Add(p *player.Player, id int32, count int64) pb_common.ErrCode {
	if p == nil || id <= 0 || count <= 0 {
		return pb_common.ErrCode_PARAM
	}
	cfg := glconf.GetItemCfgNoErr(id)
	if cfg.GetType() != asset.ItemTypeNormal {
		return pb_common.ErrCode_CONFIG_UNAVAILABLE
	}
	return addBalance(p, id, count)
}

// addBalance 将已确认类型的普通资源计入余额，成功后才更新存档和待推送数据。
func addBalance(p *player.Player, id int32, count int64) pb_common.ErrCode {
	mgr := p.GetAssetMgr()
	if mgr == nil {
		mgr = asset.New(nil)
	}
	if !mgr.Add(uint64(id), count) {
		return pb_common.ErrCode_PARAM
	}
	p.SetAssetMgr(mgr)
	p.MarkDirty()
	after := mgr.Get(uint64(id))
	tlog.Log.Info("[assets/addBalance] 增加资源, item=%v before=%v after=%v pid=%v", id, after-count, after, p.GetUID())
	return pb_common.ErrCode_OK
}
