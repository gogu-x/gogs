package equipment

import (
	"sort"

	"github.com/gogu-x/gogs/game/play/internal/player/role"
	"github.com/gogu-x/gogs/glconf"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
	"github.com/gogu-x/gogs/pb/cspb/pb_equipment"
)

// ChangeRoleEquipment validates configured slots and updates the in-memory loadout.
func ChangeRoleEquipment(
	roleMgr *role.Mgr,
	equipmentMgr *Mgr,
	slot int32,
	equipmentID string,
) pb_common.ErrCode {
	if glconf.GetEquipmentSlotCfg(slot) == nil {
		return pb_common.ErrCode_PARAM
	}
	character, ok := roleMgr.GetCharacter()
	if !ok || equipmentMgr == nil {
		return pb_common.ErrCode_PARAM
	}
	if equipmentID != "" {
		item, exists := equipmentMgr.Get(equipmentID)
		if !exists {
			return pb_common.ErrCode_PARAM
		}
		config := glconf.GetBattleEquipCfg(item.GetConfigID())
		if config == nil {
			return pb_common.ErrCode_INTERNAL
		}
		if config.GetSlot() != slot {
			return pb_common.ErrCode_PARAM
		}
	}
	currentIDs := character.GetEquipmentIDs()
	updatedIDs := make([]string, 0, len(currentIDs)+1)
	for _, currentID := range currentIDs {
		item, exists := equipmentMgr.Get(currentID)
		if !exists {
			updatedIDs = append(updatedIDs, currentID)
			continue
		}
		config := glconf.GetBattleEquipCfg(item.GetConfigID())
		if config == nil {
			return pb_common.ErrCode_INTERNAL
		}
		if config.GetSlot() != slot {
			updatedIDs = append(updatedIDs, currentID)
		}
	}
	if equipmentID != "" {
		updatedIDs = append(updatedIDs, equipmentID)
	}
	character.SetEquipmentIDs(updatedIDs)
	return pb_common.ErrCode_OK
}

// BuildRoleEquipmentData 返回角色装备实例、穿戴状态及服务端计算的实际属性。
func BuildRoleEquipmentData(
	roleMgr *role.Mgr,
	equipmentMgr *Mgr,
) (*pb_equipment.RoleEquipmentData, pb_common.ErrCode) {
	character, ok := roleMgr.GetCharacter()
	if !ok || equipmentMgr == nil {
		return nil, pb_common.ErrCode_PARAM
	}
	equipped := make(map[string]struct{})
	for _, equipmentID := range character.GetEquipmentIDs() {
		equipped[equipmentID] = struct{}{}
	}
	items := equipmentMgr.GetItems()
	if len(glconf.GetOrderedEquipmentSlots()) == 0 {
		return nil, pb_common.ErrCode_INTERNAL
	}
	data := &pb_equipment.RoleEquipmentData{
		RoleId: character.GetID(), RoleLevel: character.GetLevel(),
	}
	entries := make([]*pb_equipment.EquipmentItem, 0, len(items))
	for _, item := range items {
		configID := item.GetConfigID()
		config := glconf.GetBattleEquipCfg(configID)
		if config == nil || glconf.GetEquipmentSlotCfg(config.GetSlot()) == nil || config.GetName() == "" {
			return nil, pb_common.ErrCode_INTERNAL
		}
		itemID := item.GetID()
		entry := &pb_equipment.EquipmentItem{
			InstanceId: itemID,
			ConfigId:   configID,

			Level:       item.GetLevel(),
			RefineLevel: item.GetRefineLevel(),
		}
		_, entry.Equipped = equipped[itemID]
		modifiers := glconf.GetBattleEquipAttributes(config)
		entry.MaxHp, entry.Attack, entry.Defense, entry.Speed = modifiers[0], modifiers[1], modifiers[2], modifiers[3]
		if entry.GetEquipped() {
			data.MaxHp += entry.GetMaxHp()
			data.Attack += entry.GetAttack()
			data.Defense += entry.GetDefense()
			data.Speed += entry.GetSpeed()
		}
		entries = append(entries, entry)
	}
	sort.Slice(entries, func(i, j int) bool {
		left, right := entries[i], entries[j]
		if left.GetConfigId() == right.GetConfigId() {
			return left.GetInstanceId() < right.GetInstanceId()
		}
		return left.GetConfigId() < right.GetConfigId()
	})
	data.Items = entries
	return data, pb_common.ErrCode_OK
}
