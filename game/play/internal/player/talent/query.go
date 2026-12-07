package talent

import (
	"math"

	"github.com/gogu-x/gogs/glconf"
)

// CatalogReady 判断天赋规则和天赋目录配置是否都已加载。
func CatalogReady() bool {
	return glconf.GetValidTalentRule() != nil && glconf.GetTalentCatalog() != nil
}

// rootNodes 返回配置中声明的免费根节点集合。
func rootNodes() map[int32]bool {
	learned := make(map[int32]bool)
	for _, root := range glconf.GetTalentCatalog().GetRoots() {
		learned[root] = true
	}
	return learned
}

// EarnedPoints 根据角色等级、突破次数和天赋规则计算可获得的天赋点。
func EarnedPoints(level, breakthrough int32) int32 {
	rule := glconf.GetValidTalentRule()
	if rule == nil {
		return 0
	}
	points := int64(rule.GetBasePoints())
	if level > rule.GetLevelPointStart() {
		points += (int64(level) - int64(rule.GetLevelPointStart())) * int64(rule.GetPointsPerLevel())
	}
	if breakthrough > 0 {
		points += int64(breakthrough) * int64(rule.GetPointsPerBreakthrough())
	}
	if points > int64(rule.GetMaxPoints()) {
		return rule.GetMaxPoints()
	}
	return int32(points)
}

// PlayerEarnedPoints 根据玩家当前角色等级和突破次数计算可获得的天赋点。
func PlayerEarnedPoints(p Player) int32 {
	character, _ := p.GetRoleMgr().GetCharacter()
	return EarnedPoints(character.GetLevel(), character.GetBreakthrough())
}

// SpentPoints 汇总已学非根节点消耗的天赋点。
func SpentPoints(mgr *Mgr) int32 {
	var spent int64
	for nodeID, learned := range mgr.GetLearned() {
		node := glconf.GetTalentNodeCfgNoErr(nodeID)
		if learned && node != nil && !node.GetIsRoot() {
			spent += int64(node.GetPointCost())
		}
	}
	if spent > math.MaxInt32 {
		return math.MaxInt32
	}
	return int32(spent)
}
