package equipment

import (
	"github.com/gogu-x/gogs/game/play/internal/player/equipment"
	"github.com/gogu-x/gogs/glconf"
)

// itemBuffs 返回装备实例按配置提供的属性词条，键为 BuffCfg.id，配置缺失时返回空 map。
func itemBuffs(item *equipment.Item) map[int32]int64 {
	return glconf.GetBattleEquipBuffs(glconf.GetBattleEquipCfgNoErr(item.GetConfigID()))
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
