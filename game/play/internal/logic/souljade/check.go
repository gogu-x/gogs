package souljade

import (
	"github.com/gogu-x/gogs/game/play/internal/player/souljade"
	"github.com/gogu-x/gogs/glconf"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
)

// checkSlot 校验槽位、魂玉归属和重复镶嵌限制。
func checkSlot(mgr *souljade.Mgr, slot int32, instanceID string) pb_common.ErrCode {
	if mgr == nil {
		return pb_common.ErrCode_LOADOUT_UNAVAILABLE
	}
	config := glconf.GetSoulJadeInit()
	if config == nil {
		return pb_common.ErrCode_CONFIG_UNAVAILABLE
	}
	if slot < 1 || slot > config.GetSoulJadeSlotCount() {
		return pb_common.ErrCode_INVALID_SLOT
	}
	if instanceID != "" {
		item := mgr.Item(instanceID)
		if item == nil {
			return pb_common.ErrCode_ITEM_NOT_OWNED
		}
		if !validItem(item) {
			return pb_common.ErrCode_INVALID_ITEM_STATE
		}
		if souljade.HasSameConfigEquipped(mgr, slot, item.GetConfigID()) {
			return pb_common.ErrCode_DUPLICATE_JADE
		}
	}
	return pb_common.ErrCode_OK
}
