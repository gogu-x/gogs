package combat

import (
	"fmt"

	"github.com/gogu-x/gogs/conf"
	"github.com/gogu-x/gogs/game/play/internal/player/attr"
	"github.com/gogu-x/gogs/game/play/internal/player/equipment"
	"github.com/gogu-x/gogs/game/play/internal/player/role"
	"github.com/gogu-x/gogs/game/play/internal/player/souljade"
	"github.com/gogu-x/gogs/game/play/internal/player/tower"
	"github.com/gogu-x/gogs/pb/cspb/pb_battle"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
	"github.com/gogu-x/tree/tlog"
)

// Player 提供组装战斗快照需要的玩家内存数据。
type Player interface {
	GetUID() uint64
	GetRoleMgr() *role.Mgr
	GetEquipmentMgr() *equipment.Mgr
	GetSoulJadeMgr() *souljade.Mgr
	GetAttrMgr() *attr.Mgr
	GetTowerMgr() *tower.Mgr
}

// BuildRole 根据玩家当前角色、技能、已穿戴装备、魂玉效果词条和属性词条汇总组装参战角色快照，角色或装备数据异常时返回错误码。
func BuildRole(p Player) (*pb_battle.Role, pb_common.ErrCode) {
	character, ok := p.GetRoleMgr().BattleCharacter()
	if !ok {
		return nil, pb_common.ErrCode_LOADOUT_UNAVAILABLE
	}
	equipmentMgr := p.GetEquipmentMgr()
	if equipmentMgr == nil {
		return nil, pb_common.ErrCode_EQUIPMENT_UNAVAILABLE
	}
	skills := character.GetSkills()
	roleSkills := make([]*pb_battle.RoleSkill, 0, len(skills))
	for _, skill := range skills {
		roleSkills = append(roleSkills, &pb_battle.RoleSkill{SkillConfigId: skill.GetConfigID(), Level: skill.GetLevel()})
	}
	equipmentIDs := character.GetEquipmentIDs()
	roleEquips := make([]*pb_battle.RoleEquip, 0, len(equipmentIDs))
	for _, equipmentID := range equipmentIDs {
		equip, ok := equipmentMgr.Get(equipmentID)
		if !ok {
			tlog.Log.Error("[combat/BuildRole] 角色装备不存在, pid=%v role=%v equipment=%v", p.GetUID(), character.GetID(), equipmentID)
			return nil, pb_common.ErrCode_EQUIPMENT_UNAVAILABLE
		}
		roleEquips = append(roleEquips, &pb_battle.RoleEquip{
			EquipId: equip.GetID(), EquipConfigId: equip.GetConfigID(),
			Level: equip.GetLevel(), RefineLevel: equip.GetRefineLevel(),
		})
	}
	return &pb_battle.Role{
		RoleId:                 character.GetID(),
		RoleConfigId:           character.GetConfigID(),
		Level:                  character.GetLevel(),
		Star:                   character.GetStar(),
		Breakthrough:           character.GetBreakthrough(),
		Skills:                 roleSkills,
		Equips:                 roleEquips,
		SoulJadeEffectAffixIds: souljade.EffectAffixIDs(p.GetSoulJadeMgr()),
		Buffs:                  p.GetAttrMgr().Totals(),
	}, pb_common.ErrCode_OK
}

// BuildTowerRequest 用玩家当前爬塔层数和角色快照组装爬塔战斗请求，只沿用客户端的加入参数，不修改入参。
func BuildTowerRequest(p Player, incoming *pb_battle.StartBattleReq) (*pb_battle.StartBattleReq, pb_common.ErrCode) {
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
