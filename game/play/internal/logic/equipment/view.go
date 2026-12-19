package equipment

import (
	"sort"

	"github.com/gogu-x/gogs/game/play/internal/logic/loadout"
	"github.com/gogu-x/gogs/game/play/internal/player"
	"github.com/gogu-x/gogs/game/play/internal/player/equipment"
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
	if glconf.GetEquipmentSlotCount() == 0 {
		return nil, pb_common.ErrCode_CONFIG_UNAVAILABLE
	}
	// 与战斗快照一样按实例编号查找，避免旧档中编号不匹配的背包记录重复计入属性。
	equipped := make(map[*equipment.Item]bool)
	for _, id := range character.GetEquipmentIDs() {
		if item, exists := mgr.Get(id); exists {
			equipped[item] = true
		}
	}
	var bonuses loadout.Bonuses
	items := mgr.GetItems()
	entries := make([]*pb_equipment.EquipmentItem, 0, len(items))
	for _, item := range items {
		configID := item.GetConfigID()
		config := glconf.GetBattleEquipCfgNoErr(configID)
		if config == nil || glconf.GetEquipmentSlotCfg(config.GetSlot()) == nil {
			return nil, pb_common.ErrCode_CONFIG_UNAVAILABLE
		}
		buffs := glconf.GetBattleEquipBuffs(config)
		entry := &pb_equipment.EquipmentItem{
			InstanceId: item.GetID(), ConfigId: configID, Level: item.GetLevel(), RefineLevel: item.GetRefineLevel(),
			Equipped: equipped[item], Buffs: loadout.PackBuffs(buffs),
		}
		if entry.Equipped {
			bonuses.AddBuffs(buffs)
			delete(equipped, item)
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
	return &pb_equipment.RoleEquipmentData{
		RoleId: character.GetID(), RoleLevel: character.GetLevel(),
		Items: entries, Buffs: loadout.PackBuffs(bonuses.Buffs),
	}, pb_common.ErrCode_OK
}
