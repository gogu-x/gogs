package souljade

import (
	"github.com/gogu-x/gogs/game/play/internal/logic/loadout"
	"github.com/gogu-x/gogs/game/play/internal/player"
	"github.com/gogu-x/gogs/game/play/internal/player/souljade"
	"github.com/gogu-x/gogs/glconf"
)

// addJadeBuffs 先按本玉合道比例增强其余数值词条并四舍五入，再汇入角色属性。
func addJadeBuffs(result *loadout.Bonuses, item *souljade.Item) {
	multiplier := int64(1000)
	if index := souljade.AffixIndex(item, glconf.SoulJadeHedaoID); index >= 0 {
		multiplier += int64(item.GetAffixes()[index].GetPermille())
	}
	for _, affix := range item.GetAffixes() {
		if affix.GetAttribute() == glconf.SoulJadeHedaoID {
			continue
		}
		value := (int64(affix.GetPermille())*multiplier + 500) / 1000
		result.AddBuff(affix.GetAttribute(), value)
	}
}

// BattleBonuses 按镶嵌顺序收集每枚魂玉的被动及自身等级，单独汇总洗练数值。
func BattleBonuses(p *player.Player) loadout.Bonuses {
	var result loadout.Bonuses
	for _, item := range equippedItems(p.GetSoulJadeMgr()) {
		id := glconf.GetSoulJadeCfgNoErr(item.GetConfigID()).GetInnateEffectID()
		result.AddPassive(id, item.GetLevel())
		addJadeBuffs(&result, item)
	}
	return result
}
