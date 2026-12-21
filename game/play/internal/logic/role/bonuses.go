package role

import (
	"github.com/gogu-x/gogs/game/play/internal/logic/loadout"
	"github.com/gogu-x/gogs/game/play/internal/player"
	"github.com/gogu-x/gogs/glconf"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
)

// BattleBonuses 读取角色已保存的主动技能与等级，未配置个人技能时使用角色表的默认技能。
func BattleBonuses(p *player.Player) (loadout.Bonuses, pb_common.ErrCode) {
	var result loadout.Bonuses
	character, ok := p.GetRoleMgr().GetCharacter()
	if !ok {
		return result, pb_common.ErrCode_LOADOUT_UNAVAILABLE
	}
	for _, skill := range character.GetSkills() {
		if !loadout.ValidSkill(skill.GetConfigID(), skill.GetLevel(), glconf.SkillActive) {
			return loadout.Bonuses{}, pb_common.ErrCode_LOADOUT_UNAVAILABLE
		}
		result.AddSkill(skill.GetConfigID(), skill.GetLevel())
	}
	if len(result.Skills) > 0 {
		return result, pb_common.ErrCode_OK
	}
	if config := glconf.GetBattleRoleCfg(character.GetConfigID()); config != nil {
		for _, id := range config.ActiveSkillIDs {
			if !loadout.ValidSkill(id, 1, glconf.SkillActive) {
				return loadout.Bonuses{}, pb_common.ErrCode_LOADOUT_UNAVAILABLE
			}
			result.AddSkill(id, 1)
		}
	}
	return result, pb_common.ErrCode_OK
}
