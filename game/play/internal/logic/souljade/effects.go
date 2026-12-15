package souljade

import (
	"github.com/gogu-x/gogs/game/play/internal/player/souljade"
	"github.com/gogu-x/gogs/glconf"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
)

// EffectAffixIDs 返回已装备魂玉的有效效果词条，同类型效果按槽位顺序取首个。
func EffectAffixIDs(mgr *souljade.Mgr) []int32 {
	seenEffects := make(map[pb.EffectType]bool)
	var ids []int32
	for _, item := range equippedItems(mgr) {
		for _, affix := range item.GetAffixes() {
			effect := glconf.GetValidSoulJadeEffectAffix(affix.GetAttribute())
			if effect == nil || seenEffects[effect.GetEffectType()] {
				continue
			}
			seenEffects[effect.GetEffectType()] = true
			ids = append(ids, effect.GetCfgID())
		}
	}
	return ids
}
