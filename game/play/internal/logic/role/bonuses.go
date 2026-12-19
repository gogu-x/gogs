package role

import (
	"github.com/gogu-x/gogs/game/play/internal/logic/loadout"
	"github.com/gogu-x/gogs/game/play/internal/player"
	"github.com/gogu-x/gogs/glconf"
	"github.com/gogu-x/gogs/pb/cspb/pb_battle"
)

// BattleBonuses 读取角色已保存的主动技能与等级，未配置个人技能时使用角色表的默认技能。
func BattleBonuses(p *player.Player) loadout.Bonuses {
	var result loadout.Bonuses
	character, ok := p.GetRoleMgr().GetCharacter()
	if !ok {
		return result
	}
	for _, skill := range character.GetSkills() {
		result.ActiveSkills = append(result.ActiveSkills, &pb_battle.RoleSkill{
			SkillConfigId: skill.GetConfigID(), Level: skill.GetLevel(),
		})
	}
	if len(result.ActiveSkills) > 0 {
		return result
	}
	if config := glconf.GetBattleRoleCfg(character.GetConfigID()); config != nil {
		for _, id := range config.ActiveSkillIDs {
			if id > 0 {
				result.ActiveSkills = append(result.ActiveSkills, &pb_battle.RoleSkill{SkillConfigId: id, Level: 1})
			}
		}
	}
	return result
}
