package talent

import (
	"math"

	"github.com/gogu-x/gogs/game/play/internal/logic/loadout"
	"github.com/gogu-x/gogs/game/play/internal/player"
	"github.com/gogu-x/gogs/game/play/internal/player/talent"
	"github.com/gogu-x/gogs/glconf"
)

// BattleBonuses 从当前已学节点读取天赋属性，包含已记录的免费根节点。
func BattleBonuses(p *player.Player) loadout.Bonuses {
	var result loadout.Bonuses
	for _, id := range p.GetTalentMgr().LearnedNodes() {
		node := glconf.GetTalentNodeCfgNoErr(id)
		glconf.RangeConfigBuffs(node.GetBuffs(), result.AddBuff)
	}
	return result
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
func PlayerEarnedPoints(p *player.Player) int32 {
	character, _ := p.GetRoleMgr().GetCharacter()
	return EarnedPoints(character.GetLevel(), character.GetBreakthrough())
}

// New 按天赋配置为新玩家初始化免费根节点。
func New() *talent.Mgr {
	if !catalogReady() {
		return nil
	}
	return talent.New(glconf.GetTalentCatalog().GetRoots())
}

// catalogReady 判断天赋规则和天赋目录配置是否都已加载。
func catalogReady() bool {
	return glconf.GetValidTalentRule() != nil && glconf.GetTalentCatalog() != nil
}

// spentPoints 汇总已学非根节点消耗的天赋点。
func spentPoints(mgr *talent.Mgr) int32 {
	var spent int64
	for _, nodeID := range mgr.LearnedNodes() {
		node := glconf.GetTalentNodeCfgNoErr(nodeID)
		if node != nil && !node.GetIsRoot() {
			spent += int64(node.GetPointCost())
		}
	}
	if spent > math.MaxInt32 {
		return math.MaxInt32
	}
	return int32(spent)
}
