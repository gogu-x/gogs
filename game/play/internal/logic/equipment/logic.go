package equipment

import (
	"github.com/gogu-x/gogs/def"
	"github.com/gogu-x/gogs/game/play/internal/logic/task"
	"github.com/gogu-x/gogs/game/play/internal/player"
	"github.com/gogu-x/gogs/game/play/internal/player/attr"
	"github.com/gogu-x/gogs/glconf"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
)

// Change 把装备穿到指定槽位并替换该槽位原有装备，equipmentID 为空时卸下该槽位，同步刷新装备属性词条。
func Change(p *player.Player, slot int32, equipmentID string) pb_common.ErrCode {
	if code := checkChange(p, slot, equipmentID); code != pb_common.ErrCode_OK {
		return code
	}
	character, _ := p.GetRoleMgr().GetCharacter()
	mgr, attrs := p.GetEquipmentMgr(), p.GetAttrMgr()
	removed := character.ReplaceEquipment(equipmentID, func(id string) bool {
		item, exists := mgr.Get(id)
		return exists && glconf.GetBattleEquipCfgNoErr(item.GetConfigID()).GetSlot() == slot
	})
	for _, id := range removed {
		attrs.Remove(source(id))
	}
	if equipmentID != "" {
		item, _ := mgr.Get(equipmentID)
		attrs.Set(source(equipmentID), itemBuffs(item))
	}
	p.MarkDirty()
	if equipmentID != "" {
		task.Publish(p, task.Event{Goal: def.TaskChangeEquipment, Count: 1})
	}
	return pb_common.ErrCode_OK
}

// RebuildAttrs 按角色当前穿戴的装备重建全部装备属性词条，玩家加载时调用。
func RebuildAttrs(p *player.Player) {
	attrs := p.GetAttrMgr()
	attrs.RemoveKind(attr.KindEquipment)
	character, _ := p.GetRoleMgr().GetCharacter()
	for _, id := range character.GetEquipmentIDs() {
		if item, exists := p.GetEquipmentMgr().Get(id); exists {
			attrs.Set(source(id), itemBuffs(item))
		}
	}
}

// source 返回装备实例对应的属性词条来源。
func source(equipmentID string) attr.Source {
	return attr.Source{Kind: attr.KindEquipment, ID: equipmentID}
}

// checkChange 校验槽位配置、角色存在、装备归属，以及装备配置的槽位与请求槽位一致。
func checkChange(p *player.Player, slot int32, equipmentID string) pb_common.ErrCode {
	if glconf.GetEquipmentSlotCfg(slot) == nil {
		return pb_common.ErrCode_INVALID_SLOT
	}
	character, ok := p.GetRoleMgr().GetCharacter()
	mgr := p.GetEquipmentMgr()
	if !ok || mgr == nil {
		return pb_common.ErrCode_EQUIPMENT_UNAVAILABLE
	}
	if equippedConfigMissing(mgr, character.GetEquipmentIDs()) {
		return pb_common.ErrCode_CONFIG_UNAVAILABLE
	}
	// 装备编号为空表示卸下槽位，不需要校验装备
	if equipmentID == "" {
		return pb_common.ErrCode_OK
	}
	item, exists := mgr.Get(equipmentID)
	if !exists {
		return pb_common.ErrCode_ITEM_NOT_OWNED
	}
	config := glconf.GetBattleEquipCfgNoErr(item.GetConfigID())
	if config == nil {
		return pb_common.ErrCode_CONFIG_UNAVAILABLE
	}
	if config.GetSlot() != slot {
		return pb_common.ErrCode_INVALID_SLOT
	}
	return pb_common.ErrCode_OK
}
