package souljade

import (
	"github.com/gogu-x/gogs/game/play/internal/player"
	"github.com/gogu-x/gogs/game/play/internal/player/attr"
	"github.com/gogu-x/gogs/game/play/internal/player/souljade"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
)

// Change 把魂玉实例放入指定槽位，instanceID 为空时卸下该槽位。
func Change(p *player.Player, slot int32, instanceID string) pb_common.ErrCode {
	mgr := p.GetSoulJadeMgr()
	if code := checkSlot(mgr, slot, instanceID); code != pb_common.ErrCode_OK {
		return code
	}
	previous := mgr.SetSlot(slot, instanceID)
	attrs := p.GetAttrMgr()
	attrs.Remove(source(previous))
	if instanceID != "" {
		attrs.Set(source(instanceID), itemBuffs(mgr.Item(instanceID)))
	}
	p.MarkDirty()
	return pb_common.ErrCode_OK
}

// RebuildAttrs 按当前镶嵌的魂玉重建全部魂玉属性词条，玩家加载时调用；同一定义的魂玉只计算一次。
func RebuildAttrs(p *player.Player) {
	attrs := p.GetAttrMgr()
	attrs.RemoveKind(attr.KindSoulJade)
	for _, item := range equippedItems(p.GetSoulJadeMgr()) {
		attrs.Set(source(item.GetID()), itemBuffs(item))
	}
}

// syncEquipped 在魂玉词条变化后刷新该魂玉的属性词条，魂玉未镶嵌时不做处理。
func syncEquipped(p *player.Player, instanceID string) {
	if souljade.IsEquipped(p.GetSoulJadeMgr(), instanceID) {
		p.GetAttrMgr().Set(source(instanceID), itemBuffs(p.GetSoulJadeMgr().Item(instanceID)))
	}
}

// source 返回魂玉实例对应的属性词条来源。
func source(instanceID string) attr.Source {
	return attr.Source{Kind: attr.KindSoulJade, ID: instanceID}
}
