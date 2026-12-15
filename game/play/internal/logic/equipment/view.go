package equipment

import (
	"sort"

	"github.com/gogu-x/gogs/game/play/internal/player"
	"github.com/gogu-x/gogs/game/play/internal/player/attr"
	"github.com/gogu-x/gogs/glconf"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
	"github.com/gogu-x/gogs/pb/cspb/pb_equipment"
)

// BuildData 把角色装备实例、穿戴状态、每件装备的属性词条和已穿戴装备的词条汇总转换为协议数据，数据或配置异常时返回错误码。
func BuildData(p *player.Player) (*pb_equipment.RoleEquipmentData, pb_common.ErrCode) {
	character, ok := p.GetRoleMgr().GetCharacter()
	mgr := p.GetEquipmentMgr()
	if !ok || mgr == nil {
		return nil, pb_common.ErrCode_EQUIPMENT_UNAVAILABLE
	}
	if len(glconf.GetOrderedEquipmentSlots()) == 0 {
		return nil, pb_common.ErrCode_CONFIG_UNAVAILABLE
	}
	equipped := make(map[string]struct{})
	for _, equipmentID := range character.GetEquipmentIDs() {
		equipped[equipmentID] = struct{}{}
	}
	data := &pb_equipment.RoleEquipmentData{RoleId: character.GetID(), RoleLevel: character.GetLevel(), Buffs: p.GetAttrMgr().TotalsOf(attr.KindEquipment)}
	items := mgr.GetItems()
	entries := make([]*pb_equipment.EquipmentItem, 0, len(items))
	for _, item := range items {
		configID := item.GetConfigID()
		config := glconf.GetBattleEquipCfgNoErr(configID)
		if config == nil || glconf.GetEquipmentSlotCfg(config.GetSlot()) == nil {
			return nil, pb_common.ErrCode_CONFIG_UNAVAILABLE
		}
		entry := &pb_equipment.EquipmentItem{InstanceId: item.GetID(), ConfigId: configID, Level: item.GetLevel(), RefineLevel: item.GetRefineLevel(), Buffs: attr.Pack(itemBuffs(item))}
		_, entry.Equipped = equipped[item.GetID()]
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
