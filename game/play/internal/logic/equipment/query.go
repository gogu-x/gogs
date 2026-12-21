package equipment

import (
	"github.com/gogu-x/gogs/game/play/internal/logic/loadout"
	"github.com/gogu-x/gogs/game/play/internal/player"
	"github.com/gogu-x/gogs/game/play/internal/player/equipment"
	"github.com/gogu-x/gogs/glconf"
	"github.com/gogu-x/gogs/pb/cspb/pb_battle"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
	"github.com/gogu-x/tree/tlog"
)

// BattleData 按穿戴顺序一次收集装备快照、属性词条和主动技能，同一实例只提供一次加成。
func BattleData(p *player.Player) ([]*pb_battle.RoleEquip, loadout.Bonuses, pb_common.ErrCode) {
	character, ok := p.GetRoleMgr().GetCharacter()
	mgr := p.GetEquipmentMgr()
	if !ok || mgr == nil {
		return nil, loadout.Bonuses{}, pb_common.ErrCode_EQUIPMENT_UNAVAILABLE
	}
	ids := character.GetEquipmentIDs()
	equips := make([]*pb_battle.RoleEquip, 0, len(ids))
	seen := make(map[string]bool, len(ids))
	var bonuses loadout.Bonuses
	for _, id := range ids {
		item, exists := mgr.Get(id)
		if !exists {
			tlog.Log.Error("[equipment/BattleData] 角色装备不存在, pid=%v role=%v equipment=%v", p.GetUID(), character.GetID(), id)
			return nil, loadout.Bonuses{}, pb_common.ErrCode_EQUIPMENT_UNAVAILABLE
		}
		equips = append(equips, &pb_battle.RoleEquip{
			EquipId: item.GetID(), EquipConfigId: item.GetConfigID(),
			Level: item.GetLevel(), RefineLevel: item.GetRefineLevel(),
		})
		if seen[id] {
			continue
		}
		seen[id] = true
		cfg := glconf.GetBattleEquipCfg(item.GetConfigID())
		bonuses.AddBuffs(glconf.GetBattleEquipBuffs(cfg))
		if skillID := cfg.GetActiveSkillID(); skillID != 0 {
			if !loadout.ValidSkill(skillID, 1, glconf.SkillActive) {
				return nil, loadout.Bonuses{}, pb_common.ErrCode_EQUIPMENT_UNAVAILABLE
			}
			bonuses.AddSkill(skillID, 1)
		}
	}
	return equips, bonuses, pb_common.ErrCode_OK
}

// equippedConfigMissing 判断角色已穿戴的装备中是否有配置缺失的实例，换装前用来发现存档数据异常。
func equippedConfigMissing(mgr *equipment.Mgr, equipmentIDs []string) bool {
	for _, id := range equipmentIDs {
		item, exists := mgr.Get(id)
		if exists && glconf.GetBattleEquipCfgNoErr(item.GetConfigID()) == nil {
			return true
		}
	}
	return false
}
