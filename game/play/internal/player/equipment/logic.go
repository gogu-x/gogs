package equipment

import (
	"github.com/gogu-x/gogs/game/play/internal/player/attr"
	"github.com/gogu-x/gogs/game/play/internal/player/role"
	"github.com/gogu-x/gogs/glconf"
)

// Player 提供装备模块需要的玩家内存数据。
type Player interface {
	GetUID() uint64
	GetRoleMgr() *role.Mgr
	GetEquipmentMgr() *Mgr
	GetAttrMgr() *attr.Mgr
	MarkDirty()
}

// Change 把装备穿到指定槽位并替换该槽位原有装备，equipmentID 为空时卸下该槽位，同步刷新装备属性词条，调用前须由 ctl 完成校验。
func Change(p Player, slot int32, equipmentID string) {
	character, _ := p.GetRoleMgr().GetCharacter()
	mgr, attrs := p.GetEquipmentMgr(), p.GetAttrMgr()
	currentIDs := character.GetEquipmentIDs()
	updatedIDs := make([]string, 0, len(currentIDs)+1)
	for _, currentID := range currentIDs {
		item, exists := mgr.Get(currentID)
		if exists && glconf.GetBattleEquipCfgNoErr(item.GetConfigID()).GetSlot() == slot {
			attrs.Remove(source(currentID))
			continue
		}
		updatedIDs = append(updatedIDs, currentID)
	}
	if equipmentID != "" {
		updatedIDs = append(updatedIDs, equipmentID)
		item, _ := mgr.Get(equipmentID)
		attrs.Set(source(equipmentID), ItemBuffs(item))
	}
	character.SetEquipmentIDs(updatedIDs)
	p.MarkDirty()
}

// RebuildAttrs 按角色当前穿戴的装备重建全部装备属性词条，玩家加载时调用。
func RebuildAttrs(p Player) {
	attrs := p.GetAttrMgr()
	attrs.RemoveKind(attr.KindEquipment)
	character, _ := p.GetRoleMgr().GetCharacter()
	for _, id := range character.GetEquipmentIDs() {
		if item, exists := p.GetEquipmentMgr().Get(id); exists {
			attrs.Set(source(id), ItemBuffs(item))
		}
	}
}

// source 返回装备实例对应的属性词条来源。
func source(equipmentID string) attr.Source {
	return attr.Source{Kind: attr.KindEquipment, ID: equipmentID}
}
