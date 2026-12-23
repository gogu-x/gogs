package multirealm

import (
	"fmt"
	"sort"
	"strings"

	"github.com/gogu-x/gogs/conf"
	"github.com/gogu-x/gogs/def"
	"github.com/gogu-x/gogs/game/battle"
	"github.com/gogu-x/gogs/game/cross"
	"github.com/gogu-x/gogs/game/play/internal/logic/assets"
	"github.com/gogu-x/gogs/game/play/internal/logic/combat"
	"github.com/gogu-x/gogs/game/play/internal/logic/room"
	"github.com/gogu-x/gogs/game/play/internal/player"
	"github.com/gogu-x/gogs/glconf"
	"github.com/gogu-x/gogs/pb/cspb/pb_battle"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
	"github.com/gogu-x/gogs/pb/cspb/pb_multirealm"
	"github.com/gogu-x/gogs/pb/cspb/pb_room"
	"github.com/gogu-x/gogs/pb/sspb"
)

// ValidateRealmAccess 在配置表已加载时校验玩家进入指定秘境关卡的境界与前置首领条件。
func ValidateRealmAccess(p *player.Player, realmID string) pb_common.ErrCode {
	if p == nil || p.GetUID() == 0 || realmID == "" {
		return pb_common.ErrCode_INVALID_CROSS_REQUEST
	}
	rows := glconf.GetAllRealmMapCfg()
	if len(rows) == 0 {
		return pb_common.ErrCode_OK
	}
	var cfg *glconf.RealmMapCfg
	for _, row := range rows {
		if row.GetRealmID() == realmID {
			cfg = row
			break
		}
	}
	if cfg == nil {
		return pb_common.ErrCode_PARAM
	}
	if cfg.MinRealmID > 0 && p.GetCultivationMgr().GetRealmID() < cfg.MinRealmID {
		return pb_common.ErrCode_INVALID_BATTLE_REQUEST
	}
	if cfg.RequireBossRealmID == "" {
		return pb_common.ErrCode_OK
	}
	var reqCfg *glconf.RealmMapCfg
	for _, row := range rows {
		if row.GetRealmID() == cfg.RequireBossRealmID {
			reqCfg = row
			break
		}
	}
	if reqCfg == nil {
		return pb_common.ErrCode_CONFIG_UNAVAILABLE
	}
	progress := p.GetRealmProgress(reqCfg.RealmID)
	for _, pt := range glconf.GetAllRealmPointCfg() {
		if pt.GetLayoutID() == reqCfg.LayoutID && pt.GetKind() == "boss" && progress.Cleared[pt.GetPointID()] {
			return pb_common.ErrCode_OK
		}
	}
	return pb_common.ErrCode_INVALID_BATTLE_REQUEST
}

// BuildEnterCall 校验玩家选择的秘境关卡与单人/组队模式，组装权威角色快照并驱动跨服玩法创建底层房间。
func BuildEnterCall(p *player.Player, req *pb_multirealm.EnterMultiRealmReq) (*cross.CallService, pb_common.ErrCode) {
	if req == nil || req.GetRealmId() == "" {
		return nil, pb_common.ErrCode_INVALID_CROSS_REQUEST
	}
	mode := req.GetMode()
	if mode != pb_room.RoomMode_ROOM_MODE_SOLO && mode != pb_room.RoomMode_ROOM_MODE_TEAM {
		return nil, pb_common.ErrCode_INVALID_CROSS_REQUEST
	}
	if code := ValidateRealmAccess(p, req.GetRealmId()); code != pb_common.ErrCode_OK {
		return nil, code
	}
	profile, code := room.BuildMemberProfile(p)
	if code != pb_common.ErrCode_OK {
		return nil, code
	}
	return &cross.CallService{
		ServiceName: def.CrossMultiRealm,
		Message: &sspb.CrossEnterMultiRealmReq{
			Creator:    profile,
			RealmId:    req.GetRealmId(),
			Mode:       mode,
			MaxMembers: req.GetMaxMembers(),
		},
	}, pb_common.ErrCode_OK
}

// BuildJoinCall 校验玩家多人秘境参与资格与房间路由（支持 room_id 直达或 6 位短房间码跨节点检索），组装本人权威角色快照并进队。
func BuildJoinCall(p *player.Player, req *pb_multirealm.JoinMultiRealmReq) (interface{}, pb_common.ErrCode) {
	if req == nil {
		return nil, pb_common.ErrCode_INVALID_CROSS_REQUEST
	}
	profile, code := room.BuildMemberProfile(p)
	if code != pb_common.ErrCode_OK {
		return nil, code
	}
	roomID := strings.TrimSpace(req.GetRoomId())
	roomCode := strings.TrimSpace(req.GetRoomCode())
	if roomID != "" {
		if _, _, ok := def.CrossRoomRoute(roomID); !ok {
			if roomCode == "" {
				roomCode = roomID
			} else {
				return nil, pb_common.ErrCode_INVALID_CROSS_REQUEST
			}
		} else {
			return &cross.CallRoom{
				RoomID:      roomID,
				ActorPrefix: def.CrossRoomActorPrefix,
				Message: &sspb.CrossJoinRoomReq{
					RoomId:  roomID,
					PlayKey: def.PlayKeyMultiRealm,
					Member:  profile,
				},
			}, pb_common.ErrCode_OK
		}
	}
	if roomCode == "" {
		return nil, pb_common.ErrCode_INVALID_CROSS_REQUEST
	}
	return &cross.CallAllServices{
		ServiceName: def.CrossMultiRealm,
		Message: &sspb.CrossJoinMultiRealmByCodeReq{
			RoomCode: roomCode,
			Member:   profile,
		},
	}, pb_common.ErrCode_OK
}

// MergeJoinByCodeResult 从全部 Cross 节点的短房间码进队响应中选取命中房间的权威结果。
func MergeJoinByCodeResult(value interface{}) *pb_multirealm.JoinMultiRealmAck {
	items, ok := value.([]interface{})
	if !ok || len(items) == 0 {
		return &pb_multirealm.JoinMultiRealmAck{Code: pb_common.ErrCode_CROSS_ROOM_NOT_FOUND}
	}
	bestCode := pb_common.ErrCode_CROSS_ROOM_NOT_FOUND
	for _, item := range items {
		ack, valid := item.(*sspb.CrossJoinMultiRealmByCodeAck)
		if !valid || ack == nil {
			continue
		}
		if ack.GetCode() == pb_common.ErrCode_OK || ack.GetRoom() != nil {
			return &pb_multirealm.JoinMultiRealmAck{Code: ack.GetCode(), Room: ack.GetRoom()}
		}
		if ack.GetCode() != pb_common.ErrCode_CROSS_ROOM_NOT_FOUND {
			bestCode = ack.GetCode()
		}
	}
	return &pb_multirealm.JoinMultiRealmAck{Code: bestCode}
}

// BuildListRoomsCall 构造向全部存活 Cross 节点查询指定秘境公开招募房间的聚合请求。
func BuildListRoomsCall(req *pb_multirealm.ListMultiRealmRoomsReq) *cross.CallAllServices {
	var realmID string
	if req != nil {
		realmID = strings.TrimSpace(req.GetRealmId())
	}
	return &cross.CallAllServices{
		ServiceName: def.CrossMultiRealm,
		Message: &sspb.CrossListMultiRealmRoomsReq{
			RealmId:        realmID,
			OriginServerId: uint32(conf.ServerID),
		},
	}
}

// MergeListedRooms 合并多个 Cross 节点返回的公开招募房间列表并按短房间码稳定排序。
func MergeListedRooms(value interface{}) []*pb_room.RoomSnapshot {
	items, ok := value.([]interface{})
	if !ok {
		return nil
	}
	var merged []*pb_room.RoomSnapshot
	seen := make(map[string]bool)
	for _, item := range items {
		ack, valid := item.(*sspb.CrossListMultiRealmRoomsAck)
		if !valid || ack == nil || ack.GetCode() != pb_common.ErrCode_OK {
			continue
		}
		for _, snap := range ack.GetRooms() {
			if snap == nil || snap.GetRoomId() == "" || seen[snap.GetRoomId()] {
				continue
			}
			seen[snap.GetRoomId()] = true
			merged = append(merged, snap)
		}
	}
	sort.Slice(merged, func(i, j int) bool {
		return merged[i].GetRoomCode() < merged[j].GetRoomCode()
	})
	return merged
}

// BuildGetStateCall 校验房间路由并构造发往目标房间 Actor 的多人秘境地图状态查询请求。
func BuildGetStateCall(uid uint64, req *pb_multirealm.GetMultiRealmStateReq) (*cross.CallRoom, pb_common.ErrCode) {
	roomID := req.GetRoomId()
	if uid == 0 {
		return nil, pb_common.ErrCode_INVALID_CROSS_REQUEST
	}
	if _, _, ok := def.CrossRoomRoute(roomID); !ok {
		return nil, pb_common.ErrCode_INVALID_CROSS_REQUEST
	}
	return &cross.CallRoom{
		RoomID:      roomID,
		ActorPrefix: def.CrossRoomActorPrefix,
		Message: &sspb.CrossGetMultiRealmStateReq{
			RoomId:   roomID,
			Operator: room.BuildEndpoint(uid),
		},
	}, pb_common.ErrCode_OK
}

// BuildClaimChestCall 校验房间路由与点位编号，构造跨服开启秘藏宝箱的请求。
func BuildClaimChestCall(uid uint64, req *pb_multirealm.ClaimMultiRealmChestReq) (*cross.CallRoom, pb_common.ErrCode) {
	roomID := req.GetRoomId()
	if uid == 0 || req == nil || req.GetPointId() <= 0 {
		return nil, pb_common.ErrCode_INVALID_CROSS_REQUEST
	}
	if _, _, ok := def.CrossRoomRoute(roomID); !ok {
		return nil, pb_common.ErrCode_INVALID_CROSS_REQUEST
	}
	return &cross.CallRoom{
		RoomID:      roomID,
		ActorPrefix: def.CrossRoomActorPrefix,
		Message: &sspb.CrossClaimMultiRealmChestReq{
			RoomId:   roomID,
			PointId:  req.GetPointId(),
			Operator: room.BuildEndpoint(uid),
		},
	}, pb_common.ErrCode_OK
}

// BuildEngagePointCall 校验玩家出战配置与多人秘境房间路由，构造向房间点位申请开战或助战的请求。
func BuildEngagePointCall(p *player.Player, incoming *pb_battle.StartBattleReq) (*cross.CallRoom, pb_common.ErrCode) {
	if p == nil || p.GetUID() == 0 || incoming == nil {
		return nil, pb_common.ErrCode_INVALID_BATTLE_REQUEST
	}
	roomID := incoming.GetRoomId()
	pointID := incoming.GetRealmPointId()
	if incoming.GetBattleType() != pb_battle.BattleType_BATTLE_TYPE_MULTI_REALM ||
		roomID == "" || pointID <= 0 || len(incoming.GetInitialMembers()) > 0 {
		return nil, pb_common.ErrCode_INVALID_BATTLE_REQUEST
	}
	if _, _, ok := def.CrossRoomRoute(roomID); !ok {
		return nil, pb_common.ErrCode_INVALID_BATTLE_REQUEST
	}
	if _, code := combat.BuildRole(p); code != pb_common.ErrCode_OK {
		return nil, code
	}
	return &cross.CallRoom{
		RoomID:      roomID,
		ActorPrefix: def.CrossRoomActorPrefix,
		Message: &sspb.CrossEngageMultiRealmPointReq{
			RoomId:   roomID,
			PointId:  pointID,
			Operator: room.BuildEndpoint(p.GetUID()),
		},
	}, pb_common.ErrCode_OK
}

// BuildBattleRequest 根据跨服房间点位仲裁回执与玩家当前权威角色数据组装提交给 BattleClient 的开战或助战请求。
func BuildBattleRequest(p *player.Player, roomID string, engage *sspb.CrossEngageMultiRealmPointAck) (*pb_battle.StartBattleReq, pb_common.ErrCode) {
	if p == nil || p.GetUID() == 0 || engage == nil || engage.GetCode() != pb_common.ErrCode_OK {
		if engage != nil && engage.GetCode() != pb_common.ErrCode_OK {
			return nil, engage.GetCode()
		}
		return nil, pb_common.ErrCode_INVALID_BATTLE_REQUEST
	}
	if engage.GetRealmId() == "" || engage.GetPointId() <= 0 || engage.GetMonsterGroupId() <= 0 {
		return nil, pb_common.ErrCode_INVALID_BATTLE_REQUEST
	}
	attacker, code := combat.BuildRole(p)
	if code != pb_common.ErrCode_OK {
		return nil, code
	}
	req := &pb_battle.StartBattleReq{
		UID:                  p.GetUID(),
		ServerID:             uint32(conf.ServerID),
		SourceNodeId:         uint32(conf.NodeId),
		BattleType:           pb_battle.BattleType_BATTLE_TYPE_MULTI_REALM,
		RoomId:               roomID,
		RealmId:              engage.GetRealmId(),
		RealmPointId:         engage.GetPointId(),
		BusinessId:           fmt.Sprintf("multirealm-%s-%d-%d", roomID, engage.GetPointId(), p.GetUID()),
		AttackerRoles:        []*pb_battle.Role{attacker},
		MonsterGroupConfigId: engage.GetMonsterGroupId(),
	}
	switch engage.GetAction() {
	case sspb.CrossMultiRealmBattleAction_CROSS_MULTI_REALM_BATTLE_ACTION_CREATE:
		req.AllowJoin = true
	case sspb.CrossMultiRealmBattleAction_CROSS_MULTI_REALM_BATTLE_ACTION_JOIN:
		if engage.GetActiveBattleId() == "" {
			return nil, pb_common.ErrCode_BATTLE_UNAVAILABLE
		}
		req.AllowJoin = false
		req.JoinBattleId = engage.GetActiveBattleId()
	default:
		return nil, pb_common.ErrCode_INVALID_BATTLE_REQUEST
	}
	return req, pb_common.ErrCode_OK
}

// BuildAbortPointCall 构造在本地提交战斗失败时通知跨服房间回滚点位预占或参战席位的请求。
func BuildAbortPointCall(uid uint64, roomID string, pointID int32, battleID string) *cross.CallRoom {
	return &cross.CallRoom{
		RoomID:      roomID,
		ActorPrefix: def.CrossRoomActorPrefix,
		Message: &sspb.CrossAbortMultiRealmBattleReq{
			RoomId:   roomID,
			PointId:  pointID,
			BattleId: battleID,
			Operator: room.BuildEndpoint(uid),
		},
	}
}

// BuildSettleBattleCall 构造将多人秘境战斗胜负同步给跨服房间以推进迷雾或释放点位锁的请求。
func BuildSettleBattleCall(uid uint64, settlement *battle.Settlement) (*cross.CallRoom, pb_common.ErrCode) {
	if uid == 0 || settlement == nil || settlement.BattleID == "" ||
		settlement.BattleType != pb_battle.BattleType_BATTLE_TYPE_MULTI_REALM ||
		settlement.RoomID == "" || settlement.RealmPointID <= 0 {
		return nil, pb_common.ErrCode_INVALID_BATTLE_REQUEST
	}
	if _, _, ok := def.CrossRoomRoute(settlement.RoomID); !ok {
		return nil, pb_common.ErrCode_INVALID_CROSS_REQUEST
	}
	return &cross.CallRoom{
		RoomID:      settlement.RoomID,
		ActorPrefix: def.CrossRoomActorPrefix,
		Message: &sspb.CrossSettleMultiRealmBattleReq{
			RoomId:   settlement.RoomID,
			PointId:  settlement.RealmPointID,
			BattleId: settlement.BattleID,
			Outcome:  settlement.Outcome,
			Operator: room.BuildEndpoint(uid),
		},
	}, pb_common.ErrCode_OK
}

// GrantReward 按物品配置向玩家发放多人秘境关卡或宝箱奖励。
func GrantReward(p *player.Player, rewardID int32, count int64) pb_common.ErrCode {
	if p == nil {
		return pb_common.ErrCode_PARAM
	}
	if rewardID <= 0 || count <= 0 {
		return pb_common.ErrCode_OK
	}
	item := glconf.GetItemCfgNoErr(rewardID)
	if item == nil {
		return pb_common.ErrCode_CONFIG_UNAVAILABLE
	}
	return assets.AddItemByConfig(p, item, count)
}

// ApplyBattleSettlement 根据跨服房间的结算回执向参战获胜玩家发放物品并构造客户端结算通知。
func ApplyBattleSettlement(p *player.Player, settlement *battle.Settlement, ack *sspb.CrossSettleMultiRealmBattleAck) (*pb_multirealm.MultiRealmBattleSettledNtf, bool) {
	ntf := &pb_multirealm.MultiRealmBattleSettledNtf{
		Code:     pb_common.ErrCode_CROSS_UNAVAILABLE,
		RoomId:   settlement.RoomID,
		RealmId:  settlement.RealmID,
		PointId:  settlement.RealmPointID,
		BattleId: settlement.BattleID,
	}
	if ack == nil {
		return ntf, false
	}
	ntf.Code = ack.GetCode()
	ntf.PointName = ack.GetPointName()
	if ack.GetCode() != pb_common.ErrCode_OK {
		return ntf, false
	}
	granted := false
	if settlement.Outcome == pb_battle.BattleOutcome_BATTLE_OUTCOME_ATTACKER_WIN &&
		ack.GetGrantReward() && ack.GetRewardId() > 0 && ack.GetRewardCount() > 0 {
		if code := GrantReward(p, ack.GetRewardId(), ack.GetRewardCount()); code != pb_common.ErrCode_OK {
			ntf.Code = code
			return ntf, false
		}
		granted = true
		ntf.RewardGranted = true
		ntf.RewardId = ack.GetRewardId()
		ntf.RewardCount = ack.GetRewardCount()
	}
	return ntf, granted
}
