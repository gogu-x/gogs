package talent

import (
	"github.com/gogu-x/gogs/game/play/internal/player/attr"
	"github.com/gogu-x/gogs/glconf"
	"github.com/gogu-x/gogs/pb/cspb/pb_talent"
)

// BuildData 把已学节点、天赋点和天赋属性词条汇总转换为协议数据，玩家没有天赋数据或配置缺失时返回 nil。
func BuildData(p Player) *pb_talent.RoleTalentData {
	catalog := glconf.GetTalentCatalog()
	mgr, earned := p.GetTalentMgr(), PlayerEarnedPoints(p)
	if mgr == nil || catalog == nil || glconf.GetValidTalentRule() == nil {
		return nil
	}
	spent := SpentPoints(mgr)
	available := earned - spent
	if available < 0 {
		available = 0
	}
	character, _ := p.GetRoleMgr().GetCharacter()
	learned := mgr.GetLearned()
	owned := make([]int32, 0, len(learned))
	for _, definition := range catalog.GetNodes() {
		if learned[definition.GetCfgID()] {
			owned = append(owned, definition.GetCfgID())
		}
	}
	return &pb_talent.RoleTalentData{EarnedPoints: earned, SpentPoints: spent, AvailablePoints: available, LearnedNodeIds: owned, Buffs: p.GetAttrMgr().TotalsOf(attr.KindTalent), RoleId: character.GetID()}
}
