package souljade

import (
	"github.com/gogu-x/gogs/game/play/internal/player"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
)

// Change 把魂玉实例放入指定槽位，instanceID 为空时卸下该槽位。
func Change(p *player.Player, slot int32, instanceID string) pb_common.ErrCode {
	mgr := p.GetSoulJadeMgr()
	if code := checkSlot(mgr, slot, instanceID); code != pb_common.ErrCode_OK {
		return code
	}
	mgr.SetSlot(slot, instanceID)
	p.MarkDirty()
	return pb_common.ErrCode_OK
}
