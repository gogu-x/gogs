package combat

import (
	"fmt"

	"github.com/gogu-x/gogs/conf"
	"github.com/gogu-x/gogs/game/play/internal/logic/equipment"
	"github.com/gogu-x/gogs/game/play/internal/logic/loadout"
	"github.com/gogu-x/gogs/game/play/internal/logic/role"
	"github.com/gogu-x/gogs/game/play/internal/logic/souljade"
	"github.com/gogu-x/gogs/game/play/internal/logic/talent"
	"github.com/gogu-x/gogs/game/play/internal/player"
	"github.com/gogu-x/gogs/glconf"
	"github.com/gogu-x/gogs/pb/cspb/pb_battle"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
)

// BuildRole 用同一套养成数据组装角色面板和参战快照。
func BuildRole(p *player.Player) (*pb_battle.Role, pb_common.ErrCode) {
	character, ok := p.GetRoleMgr().GetCharacter()
	if !ok || character.GetID() == "" {
		return nil, pb_common.ErrCode_LOADOUT_UNAVAILABLE
	}
	equips, gear, code := equipment.BattleData(p)
	if code != pb_common.ErrCode_OK {
		return nil, code
	}
	bonuses := mergeBonuses(role.BattleBonuses(p), gear, souljade.BattleBonuses(p), talent.BattleBonuses(p))
	return &pb_battle.Role{
		RoleId:             character.GetID(),
		RoleConfigId:       character.GetConfigID(),
		CultivationRealmId: p.GetCultivationMgr().GetRealmID(),
		Level:              character.GetLevel(),
		Star:               character.GetStar(),
		Breakthrough:       character.GetBreakthrough(),
		Skills:             bonuses.ActiveSkills,
		Equips:             equips,
		PassiveIds:         bonuses.PassiveIDs,
		Buffs:              loadout.PackBuffs(bonuses.Buffs),
	}, pb_common.ErrCode_OK
}

// mergeBonuses 累加属性并按来源顺序保留首个同编号技能，同一效果类型的积攒被动只取一个。
func mergeBonuses(sources ...loadout.Bonuses) loadout.Bonuses {
	var result loadout.Bonuses
	seenSkills := make(map[int32]bool)
	seenPassives := make(map[int32]bool)
	seenCharges := make(map[pb_battle.EffectType]bool)
	for _, source := range sources {
		result.AddBuffs(source.Buffs)
		for _, skill := range source.ActiveSkills {
			id := skill.GetSkillConfigId()
			if !seenSkills[id] {
				seenSkills[id] = true
				result.ActiveSkills = append(result.ActiveSkills, skill)
			}
		}
		for _, id := range source.PassiveIDs {
			passive := glconf.GetValidBattlePassive(id)
			if passive == nil || seenPassives[id] {
				continue
			}
			if passive.GetTriggerMode() == glconf.PassiveTriggerCharge {
				kind := passive.GetEffectType()
				if seenCharges[kind] {
					continue
				}
				seenCharges[kind] = true
			}
			seenPassives[id] = true
			result.PassiveIDs = append(result.PassiveIDs, id)
		}
	}
	return result
}

// BuildTowerRequest 用玩家当前爬塔层数和角色快照组装爬塔战斗请求，只沿用客户端的加入参数，不修改入参。
func BuildTowerRequest(p *player.Player, incoming *pb_battle.StartBattleReq) (*pb_battle.StartBattleReq, pb_common.ErrCode) {
	attacker, code := BuildRole(p)
	if code != pb_common.ErrCode_OK {
		return nil, code
	}
	uid, layer := p.GetUID(), p.GetTowerMgr().GetLayer()
	return &pb_battle.StartBattleReq{
		AllowJoin:            incoming.GetAllowJoin(),
		JoinBattleId:         incoming.GetJoinBattleId(),
		UID:                  uid,
		ServerID:             uint32(conf.ServerID),
		SourceNodeId:         uint32(conf.NodeId),
		BattleType:           pb_battle.BattleType_BATTLE_TYPE_TOWER,
		BusinessId:           fmt.Sprintf("tower-%d-%d", uid, layer),
		AttackerRoles:        []*pb_battle.Role{attacker},
		MonsterGroupConfigId: layer,
	}, pb_common.ErrCode_OK
}
