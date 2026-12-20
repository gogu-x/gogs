package souljade

import (
	"github.com/gogu-x/gogs/game/play/internal/logic/souljade/instance"
	"github.com/gogu-x/gogs/game/play/internal/player/souljade"
	"github.com/gogu-x/gogs/glconf"
)

// validItem 沿用发放与养成共用的魂玉实例校验规则。
func validItem(item *souljade.Item) bool {
	return instance.ValidItem(item)
}

const (
	refineAll int32 = iota
	refineAttribute
	refineSolo
	refineTeam
)

// allowCommonEffects 判断目标位置能否洗出通用特效。旧版第一、第二格的通用特效也计入每玉两条的上限。
func allowCommonEffects(item *souljade.Item, index int) bool {
	if glconf.GetSoulJadeCfgNoErr(item.GetConfigID()).GetInnateEffectID() == 0 {
		return true
	}
	if index <= instance.BranchIndex {
		return false
	}
	count := 0
	for i, affix := range item.GetAffixes() {
		if i == index {
			continue
		}
		pool := glconf.GetValidSoulJadeEffectAffix(affix.GetAttribute()).GetPool()
		if pool == glconf.SoulJadePoolSolo || pool == glconf.SoulJadePoolTeam {
			count++
		}
	}
	return count < 2
}

// refinePool 按养成位置和指定洗练范围过滤候选，剔除当前魂玉上其他位置已拥有的词条。
func refinePool(item *souljade.Item, index int, pool int32) []glconf.SoulJadeRefineCandidate {
	retained := make(map[int32]bool)
	for i, affix := range item.GetAffixes() {
		if i != index {
			retained[affix.GetAttribute()] = true
		}
	}
	allowEffects := pool != refineAttribute && allowCommonEffects(item, index)
	var candidates []glconf.SoulJadeRefineCandidate
	for _, candidate := range glconf.GetSoulJadeRefinePool(item.GetLevel()) {
		if retained[candidate.GetID()] {
			continue
		}
		if candidate.GetEffect() {
			if !allowEffects {
				continue
			}
			group := glconf.GetValidSoulJadeEffectAffix(candidate.GetID()).GetPool()
			if (pool == refineSolo && group != glconf.SoulJadePoolSolo) || (pool == refineTeam && group != glconf.SoulJadePoolTeam) {
				continue
			}
		} else if pool != refineAll && pool != refineAttribute {
			continue
		}
		candidates = append(candidates, candidate)
	}
	return candidates
}

// equippedItems 返回按槽位排列的有效魂玉，同一配置只保留首个实例。
func equippedItems(mgr *souljade.Mgr) []*souljade.Item {
	config := glconf.GetSoulJadeInit()
	if mgr == nil || config == nil {
		return nil
	}
	var equipped []*souljade.Item
	seen := make(map[int32]bool)
	for slot := int32(1); slot <= config.GetSoulJadeSlotCount(); slot++ {
		item := mgr.Item(mgr.SlotItemID(slot))
		if !validItem(item) || seen[item.GetConfigID()] {
			continue
		}
		seen[item.GetConfigID()] = true
		equipped = append(equipped, item)
	}
	return equipped
}
