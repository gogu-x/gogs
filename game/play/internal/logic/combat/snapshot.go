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
	base, code := role.BattleBonuses(p)
	if code != pb_common.ErrCode_OK {
		return nil, code
	}
	bonuses := mergeBonuses(base, gear, souljade.BattleBonuses(p), talent.BattleBonuses(p))
	return &pb_battle.Role{
		RoleId:             character.GetID(),
		RoleConfigId:       character.GetConfigID(),
		CultivationRealmId: p.GetCultivationMgr().GetRealmID(),
		Level:              character.GetLevel(),
		Star:               character.GetStar(),
		Breakthrough:       character.GetBreakthrough(),
		Skills:             bonuses.Skills,
		Equips:             equips,
		Buffs:              loadout.PackBuffs(bonuses.Buffs),
	}, pb_common.ErrCode_OK
}

// mergeBonuses 累加属性并按来源顺序保留首个同编号技能，同类积攒技能只取一个。
func mergeBonuses(sources ...loadout.Bonuses) loadout.Bonuses {
	var result loadout.Bonuses
	seenCharges := make(map[int32]bool)
	for _, source := range sources {
		result.AddBuffs(source.Buffs)
		for _, skill := range source.Skills {
			id := skill.GetSkillConfigId()
			if cfg := glconf.GetBattleSkillCfgNoErr(id); cfg != nil && cfg.ChargeKind != 0 {
				if seenCharges[cfg.ChargeKind] {
					continue
				}
				seenCharges[cfg.ChargeKind] = true
			}
			result.AddSkill(id, skill.GetLevel())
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
