package realm

import (
	"fmt"

	"github.com/gogu-x/gogs/conf"
	"github.com/gogu-x/gogs/game/battle"
	"github.com/gogu-x/gogs/game/play/internal/logic/assets"
	"github.com/gogu-x/gogs/game/play/internal/logic/combat"
	"github.com/gogu-x/gogs/game/play/internal/player"
	"github.com/gogu-x/gogs/pb/cspb/pb_battle"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
)

// canFight 校验点位存在、已揭雾、可发起战斗且尚未击杀。
func (m *layout) canFight(progress *player.RealmProgress, id int32) bool {
	pt := m.points[id]
	return pt != nil && !pt.isChest() && !progress.Cleared[id] && m.visible(pt, progress)
}

// BuildRequest 仅接受秘境入口和点号，覆盖客户端传来的怪物组、阵容、业务号与身份信息。
func BuildRequest(p *player.Player, incoming *pb_battle.StartBattleReq) (*pb_battle.StartBattleReq, pb_common.ErrCode) {
	id, pointID := incoming.GetRealmId(), incoming.GetRealmPointId()
	if incoming.GetBattleType() != pb_battle.BattleType_BATTLE_TYPE_REALM || incoming.GetAllowJoin() ||
		incoming.GetJoinBattleId() != "" || len(incoming.GetInitialMembers()) != 0 || id == "" || pointID <= 0 || p.GetUID() == 0 {
		return nil, pb_common.ErrCode_INVALID_BATTLE_REQUEST
	}
	m, code := newCatalog().accessibleLayout(p, id)
	if code != pb_common.ErrCode_OK {
		return nil, code
	}
	if !m.canFight(p.GetRealmProgress(id), pointID) {
		return nil, pb_common.ErrCode_INVALID_BATTLE_REQUEST
	}
	attacker, code := combat.BuildRole(p)
	if code != pb_common.ErrCode_OK {
		return nil, code
	}
	return &pb_battle.StartBattleReq{
		UID: p.GetUID(), ServerID: uint32(conf.ServerID), SourceNodeId: uint32(conf.NodeId),
		BattleType: pb_battle.BattleType_BATTLE_TYPE_REALM, RealmId: id, RealmPointId: pointID,
		BusinessId:    fmt.Sprintf("realm-%d-%s-%d", p.GetUID(), id, pointID),
		AttackerRoles: []*pb_battle.Role{attacker}, MonsterGroupConfigId: m.points[pointID].MonsterGroupID,
	}, pb_common.ErrCode_OK
}

// Settle 按 Game 留存的开战信息结算本人首次胜利，奖励入包后才记录击杀和揭雾。
func Settle(p *player.Player, result *battle.Settlement) *pb_battle.RealmMapAck {
	if result == nil || result.BattleID == "" || result.BattleType != pb_battle.BattleType_BATTLE_TYPE_REALM ||
		result.Outcome != pb_battle.BattleOutcome_BATTLE_OUTCOME_ATTACKER_WIN ||
		result.RealmOwnerUID == 0 || result.RealmOwnerUID != p.GetUID() || !result.IsParticipant(p.GetUID()) {
		return nil
	}
	m, code := newCatalog().lookup(result.RealmID)
	if code == pb_common.ErrCode_CONFIG_UNAVAILABLE {
		return &pb_battle.RealmMapAck{RealmId: result.RealmID, Code: code}
	}
	if code != pb_common.ErrCode_OK || !m.canFight(p.GetRealmProgress(result.RealmID), result.RealmPointID) {
		return nil
	}
	pt := m.points[result.RealmPointID]
	if pt.reward != nil {
		if code := assets.AddItemByConfig(p, pt.reward, pt.Count); code != pb_common.ErrCode_OK {
			return &pb_battle.RealmMapAck{RealmId: result.RealmID, Code: code}
		}
	}
	p.RecordRealmPoint(result.RealmID, result.RealmPointID, false)
	return m.snapshot(p)
}

// ClaimChest 在同一玩家 Actor 内串行校验、发放和记账，发放失败时保留可领取状态。
func ClaimChest(p *player.Player, id string, pointID int32) *pb_battle.RealmMapAck {
	m, code := newCatalog().accessibleLayout(p, id)
	if code != pb_common.ErrCode_OK {
		return &pb_battle.RealmMapAck{RealmId: id, Code: code}
	}
	pt := m.points[pointID]
	if pt == nil || !pt.isChest() || !m.visible(pt, p.GetRealmProgress(id)) {
		return &pb_battle.RealmMapAck{RealmId: id, Code: pb_common.ErrCode_INVALID_ITEM_STATE}
	}
	if code := assets.AddItemByConfig(p, pt.reward, pt.Count); code != pb_common.ErrCode_OK {
		return &pb_battle.RealmMapAck{RealmId: id, Code: code}
	}
	p.RecordRealmPoint(id, pointID, true)
	ack := m.snapshot(p)
	ack.ClaimedPointId = pointID
	return ack
}
