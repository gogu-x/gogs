package assets

import (
	"github.com/gogu-x/gogs/game/play/internal/player/asset"
	"github.com/gogu-x/gogs/glconf"
)

// New 按 ItemCfg 的类型和初始数量创建新玩家的公共资源。
func New() *asset.Mgr {
	var balances map[uint64]int64
	for _, item := range glconf.GetAllItemCfg() {
		if item.GetCfgID() <= 0 || item.GetType() != asset.ItemTypeNormal || item.GetInitialCount() <= 0 {
			continue
		}
		if balances == nil {
			balances = make(map[uint64]int64)
		}
		balances[uint64(item.GetCfgID())] += item.GetInitialCount()
	}
	return asset.New(balances)
}
