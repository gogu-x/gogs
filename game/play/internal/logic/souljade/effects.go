package souljade

import (
	"github.com/gogu-x/gogs/game/play/internal/logic/loadout"
	"github.com/gogu-x/gogs/game/play/internal/player"
	"github.com/gogu-x/gogs/glconf"
)

// BattleBonuses 按槽位顺序收集有效魂玉的数值词条和被动编号，效果词条不计入属性。
func BattleBonuses(p *player.Player) loadout.Bonuses {
	var result loadout.Bonuses
	for _, item := range equippedItems(p.GetSoulJadeMgr()) {
		for _, affix := range item.GetAffixes() {
			if effect := glconf.GetValidSoulJadeEffectAffix(affix.GetAttribute()); effect != nil {
				result.PassiveIDs = append(result.PassiveIDs, effect.GetPassiveID())
			} else {
				result.AddBuff(affix.GetAttribute(), int64(affix.GetPermille()))
			}
		}
	}
	return result
}
