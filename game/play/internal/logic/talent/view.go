package talent

import (
	"github.com/gogu-x/gogs/game/play/internal/logic/loadout"
	"github.com/gogu-x/gogs/game/play/internal/player"
	"github.com/gogu-x/gogs/glconf"
	"github.com/gogu-x/gogs/pb/cspb/pb_talent"
)

// BuildData 把已学节点、天赋点和天赋属性词条汇总转换为协议数据，玩家没有天赋数据或配置缺失时返回 nil。
func BuildData(p *player.Player) *pb_talent.RoleTalentData {
	catalog := glconf.GetTalentCatalog()
	mgr, earned := p.GetTalentMgr(), PlayerEarnedPoints(p)
	if mgr == nil || catalog == nil || glconf.GetValidTalentRule() == nil {
		return nil
	}
	spent := spentPoints(mgr)
	available := earned - spent
	if available < 0 {
		available = 0
	}
	character, _ := p.GetRoleMgr().GetCharacter()
	owned := make([]int32, 0)
	for _, definition := range catalog.GetNodes() {
		if mgr.HasLearned(definition.GetCfgID()) {
			owned = append(owned, definition.GetCfgID())
		}
	}
	return &pb_talent.RoleTalentData{
		EarnedPoints: earned, SpentPoints: spent, AvailablePoints: available,
		LearnedNodeIds: owned, Buffs: loadout.PackBuffs(BattleBonuses(p).Buffs), RoleId: character.GetID(),
	}
}
