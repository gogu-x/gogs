package play

import (
	"time"

	"github.com/gogu-x/gogs/cross/kit"
	"github.com/gogu-x/gogs/cross/room"
	"github.com/gogu-x/gogs/pb/cspb/pb_battle"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
	"github.com/gogu-x/gogs/pb/cspb/pb_multirealm"
	"github.com/gogu-x/gogs/pb/sspb"
	"github.com/gogu-x/tree"
)

// RegisterRoutes 将秘境局内专属消息挂载到底层宿主 RoomActor 的路由器上。
func (m *Instance) RegisterRoutes(router *tree.Router, host room.Host) {
	m.host = host
	tree.RegisterFunc(router, (*sspb.CrossGetMultiRealmStateReq)(nil), m.onGetState)
	tree.RegisterFunc(router, (*sspb.CrossEngageMultiRealmPointReq)(nil), m.onEngagePoint)
	tree.RegisterFunc(router, (*sspb.CrossBindMultiRealmBattleReq)(nil), m.onBindBattle)
	tree.RegisterFunc(router, (*sspb.CrossAbortMultiRealmBattleReq)(nil), m.onAbortBattle)
	tree.RegisterFunc(router, (*sspb.CrossSettleMultiRealmBattleReq)(nil), m.onSettleBattle)
	tree.RegisterFunc(router, (*sspb.CrossClaimMultiRealmChestReq)(nil), m.onClaimChest)
}

// ValidateJoin 执行秘境组队进房校验（校验同服/跨服策略与角色修炼境界门槛）。
func (m *Instance) ValidateJoin(_ room.Host, candidate room.Member) pb_common.ErrCode {
	if m.singleServerOnly && candidate.Endpoint.Source.ServerID != m.originServerID {
		return pb_common.ErrCode_INVALID_CROSS_REQUEST
	}
	return ValidateEntry(m.realmID, candidate.Role)
}

// OnMemberJoined 响应新队员加入准备阶段回调，预置其地图进度槽位。
func (m *Instance) OnMemberJoined(_ tree.Context, _ room.Host, member room.Member) {
	m.ensureMemberProgress(member.Endpoint.UID)
}

// OnStart 在单人建房自动开局或多人队长点击开局时加载秘境配置、初始化起始迷雾视野并广播首帧状态。
func (m *Instance) OnStart(_ tree.Context, host room.Host) pb_common.ErrCode {
	m.host = host
	layout, code := resolveMapLayout(m.realmID)
	if code != pb_common.ErrCode_OK {
		return code
	}
	m.initFromLayout(layout)
	m.started = true
	m.broadcastState()
	return pb_common.ErrCode_OK
}

// OnMemberLeft 在成员离开房间时释放其持有的未完成点位交战预占锁或参战席位，并广播最新状态。
func (m *Instance) OnMemberLeft(_ tree.Context, _ room.Host, uid uint64, _ uint64) {
	delete(m.memberStates, uid)
	changed := false
	for _, pt := range m.points {
		if pt == nil {
			continue
		}
		if pt.fighters[uid] {
			delete(pt.fighters, uid)
			changed = true
		}
		if pt.status == pb_multirealm.MultiRealmPointStatus_MULTI_REALM_POINT_STATUS_ENGAGING && pt.engagingUID == uid {
			m.failPendingJoins(pt, pb_common.ErrCode_BATTLE_CREATE_FAILED)
			pt.status = pb_multirealm.MultiRealmPointStatus_MULTI_REALM_POINT_STATUS_VISIBLE
			pt.engagingUID = 0
			pt.fighters = nil
			changed = true
		} else if pt.status == pb_multirealm.MultiRealmPointStatus_MULTI_REALM_POINT_STATUS_FIGHTING && len(pt.fighters) == 0 {
			pt.status = pb_multirealm.MultiRealmPointStatus_MULTI_REALM_POINT_STATUS_VISIBLE
			pt.activeBattleID = ""
			pt.engagingUID = 0
			changed = true
		}
	}
	if changed && m.started {
		m.broadcastState()
	}
}

// OnClose 在宿主房间关闭销毁时释放挂起的等待请求与局内运行期状态。
func (m *Instance) OnClose(_ tree.Context, _ room.Host) {
	m.started = false
	for _, pt := range m.points {
		if pt != nil {
			m.failPendingJoins(pt, pb_common.ErrCode_CROSS_ROOM_NOT_FOUND)
		}
	}
}

// failPendingJoins 向在预占窗口排队等待同场助战的请求回复失败错误码。
func (m *Instance) failPendingJoins(pt *pointRecord, code pb_common.ErrCode) {
	if pt == nil || len(pt.pendingJoins) == 0 {
		return
	}
	pending := pt.pendingJoins
	pt.pendingJoins = nil
	for _, waiter := range pending {
		if waiter.reply != nil {
			waiter.reply.Respond(&sspb.CrossEngageMultiRealmPointAck{Code: code}, nil)
		}
	}
}

// checkMemberRequest 校验房间已开局且操作者为当前房间成员。
func (m *Instance) checkMemberRequest(roomID string, op *sspb.CrossPlayerEndpoint) (kit.Endpoint, pb_common.ErrCode) {
	if m.host == nil || roomID != m.host.RoomID() {
		return kit.Endpoint{}, pb_common.ErrCode_CROSS_ROOM_NOT_FOUND
	}
	if !m.started {
		return kit.Endpoint{}, pb_common.ErrCode_INVALID_CROSS_REQUEST
	}
	ep, ok := kit.EndpointFromProto(op)
	if !ok {
		return kit.Endpoint{}, pb_common.ErrCode_INVALID_CROSS_REQUEST
	}
	if _, isMember := m.host.Member(ep.UID); !isMember {
		return kit.Endpoint{}, pb_common.ErrCode_INVALID_CROSS_REQUEST
	}
	return ep, pb_common.ErrCode_OK
}

// onGetState 校验请求者成员身份并返回当前秘境公共地图快照。
func (m *Instance) onGetState(ctx tree.Context, req *sspb.CrossGetMultiRealmStateReq) {
	if req == nil {
		ctx.Response(&sspb.CrossGetMultiRealmStateAck{Code: pb_common.ErrCode_INVALID_CROSS_REQUEST}, nil)
		return
	}
	if _, code := m.checkMemberRequest(req.GetRoomId(), req.GetOperator()); code != pb_common.ErrCode_OK {
		ctx.Response(&sspb.CrossGetMultiRealmStateAck{Code: code}, nil)
		return
	}
	m.host.Touch()
	ctx.Response(&sspb.CrossGetMultiRealmStateAck{
		Code:  pb_common.ErrCode_OK,
		State: m.snapshot(),
	}, nil)
}

// onEngagePoint 串行协调房内队员对同一怪物点位的开战创建与中途助战请求。
func (m *Instance) onEngagePoint(ctx tree.Context, req *sspb.CrossEngageMultiRealmPointReq) {
	if req == nil {
		ctx.Response(&sspb.CrossEngageMultiRealmPointAck{Code: pb_common.ErrCode_INVALID_CROSS_REQUEST}, nil)
		return
	}
	ep, code := m.checkMemberRequest(req.GetRoomId(), req.GetOperator())
	if code != pb_common.ErrCode_OK {
		ctx.Response(&sspb.CrossEngageMultiRealmPointAck{Code: code}, nil)
		return
	}
	pt := m.points[req.GetPointId()]
	if pt == nil || pt.spec == nil || pt.spec.isChest() {
		ctx.Response(&sspb.CrossEngageMultiRealmPointAck{Code: pb_common.ErrCode_INVALID_BATTLE_REQUEST}, nil)
		return
	}
	ms := m.ensureMemberProgress(ep.UID)
	if ms.fightingPointID != 0 && ms.fightingPointID != pt.pointID {
		other := m.points[ms.fightingPointID]
		if other != nil && other.fighters[ep.UID] &&
			(other.status == pb_multirealm.MultiRealmPointStatus_MULTI_REALM_POINT_STATUS_ENGAGING ||
				other.status == pb_multirealm.MultiRealmPointStatus_MULTI_REALM_POINT_STATUS_FIGHTING) {
			ctx.Response(&sspb.CrossEngageMultiRealmPointAck{Code: pb_common.ErrCode_BATTLE_IN_PROGRESS}, nil)
			return
		}
		ms.fightingPointID = 0
	}

	m.host.Touch()
	now := time.Now()
	switch pt.status {
	case pb_multirealm.MultiRealmPointStatus_MULTI_REALM_POINT_STATUS_VISIBLE:
		m.beginPointCreation(ctx, pt, ms, ep.UID, now)
	case pb_multirealm.MultiRealmPointStatus_MULTI_REALM_POINT_STATUS_FIGHTING:
		if pt.activeBattleID == "" {
			m.beginPointCreation(ctx, pt, ms, ep.UID, now)
			return
		}
		if pt.fighters == nil {
			pt.fighters = make(map[uint64]bool)
		}
		pt.fighters[ep.UID] = true
		ms.fightingPointID = pt.pointID
		ms.lastAttackedPointID = pt.pointID
		m.broadcastState()
		ctx.Response(&sspb.CrossEngageMultiRealmPointAck{
			Code:           pb_common.ErrCode_OK,
			Action:         sspb.CrossMultiRealmBattleAction_CROSS_MULTI_REALM_BATTLE_ACTION_JOIN,
			RealmId:        m.realmID,
			PointId:        pt.pointID,
			MonsterGroupId: pt.spec.monsterGroupID,
			ActiveBattleId: pt.activeBattleID,
		}, nil)
	case pb_multirealm.MultiRealmPointStatus_MULTI_REALM_POINT_STATUS_ENGAGING:
		if ep.UID == pt.engagingUID || now.Sub(pt.engagedAt) > engageLockTTL {
			if ep.UID != pt.engagingUID {
				if prev := m.memberStates[pt.engagingUID]; prev != nil && prev.fightingPointID == pt.pointID {
					prev.fightingPointID = 0
				}
			}
			m.beginPointCreation(ctx, pt, ms, ep.UID, now)
			return
		}
		if reply := ctx.RequestEnvelope(); reply != nil {
			pt.pendingJoins = append(pt.pendingJoins, pendingJoin{uid: ep.UID, reply: reply})
		}
	default:
		ctx.Response(&sspb.CrossEngageMultiRealmPointAck{Code: pb_common.ErrCode_INVALID_BATTLE_REQUEST}, nil)
	}
}

// beginPointCreation 将点位标记为开战预占态并授权当前队员创建开放共享战斗。
func (m *Instance) beginPointCreation(ctx tree.Context, pt *pointRecord, ms *memberProgress, uid uint64, now time.Time) {
	pt.status = pb_multirealm.MultiRealmPointStatus_MULTI_REALM_POINT_STATUS_ENGAGING
	pt.engagingUID = uid
	pt.engagedAt = now
	pt.activeBattleID = ""
	pt.fighters = map[uint64]bool{uid: true}
	ms.fightingPointID = pt.pointID
	ms.lastAttackedPointID = pt.pointID
	m.broadcastState()
	ctx.Response(&sspb.CrossEngageMultiRealmPointAck{
		Code:           pb_common.ErrCode_OK,
		Action:         sspb.CrossMultiRealmBattleAction_CROSS_MULTI_REALM_BATTLE_ACTION_CREATE,
		RealmId:        m.realmID,
		PointId:        pt.pointID,
		MonsterGroupId: pt.spec.monsterGroupID,
	}, nil)
}

// onBindBattle 在发起者收到 BattleCreatedNtf 后绑定权威战斗编号，将点位切为交战态并唤醒并发助战队员。
func (m *Instance) onBindBattle(ctx tree.Context, req *sspb.CrossBindMultiRealmBattleReq) {
	if req == nil || req.GetBattleId() == "" {
		ctx.Response(&sspb.CrossBindMultiRealmBattleAck{Code: pb_common.ErrCode_INVALID_CROSS_REQUEST}, nil)
		return
	}
	ep, code := m.checkMemberRequest(req.GetRoomId(), req.GetOperator())
	if code != pb_common.ErrCode_OK {
		ctx.Response(&sspb.CrossBindMultiRealmBattleAck{Code: code}, nil)
		return
	}
	pt := m.points[req.GetPointId()]
	if pt == nil || pt.spec == nil || pt.spec.isChest() {
		ctx.Response(&sspb.CrossBindMultiRealmBattleAck{Code: pb_common.ErrCode_INVALID_BATTLE_REQUEST}, nil)
		return
	}
	if pt.status == pb_multirealm.MultiRealmPointStatus_MULTI_REALM_POINT_STATUS_CLEARED {
		ctx.Response(&sspb.CrossBindMultiRealmBattleAck{Code: pb_common.ErrCode_OK, State: m.snapshot()}, nil)
		return
	}
	if pt.status == pb_multirealm.MultiRealmPointStatus_MULTI_REALM_POINT_STATUS_FIGHTING &&
		pt.activeBattleID != "" && pt.activeBattleID != req.GetBattleId() {
		ctx.Response(&sspb.CrossBindMultiRealmBattleAck{Code: pb_common.ErrCode_BATTLE_IN_PROGRESS, State: m.snapshot()}, nil)
		return
	}
	pt.status = pb_multirealm.MultiRealmPointStatus_MULTI_REALM_POINT_STATUS_FIGHTING
	pt.activeBattleID = req.GetBattleId()
	if pt.engagingUID == 0 {
		pt.engagingUID = ep.UID
	}
	if pt.fighters == nil {
		pt.fighters = make(map[uint64]bool)
	}
	pt.fighters[ep.UID] = true
	ms := m.ensureMemberProgress(ep.UID)
	ms.fightingPointID = pt.pointID
	ms.lastAttackedPointID = pt.pointID

	pending := pt.pendingJoins
	pt.pendingJoins = nil
	for _, waiter := range pending {
		if waiter.reply == nil {
			continue
		}
		if _, stillMember := m.host.Member(waiter.uid); !stillMember {
			waiter.reply.Respond(&sspb.CrossEngageMultiRealmPointAck{Code: pb_common.ErrCode_CROSS_ROOM_NOT_FOUND}, nil)
			continue
		}
		pt.fighters[waiter.uid] = true
		wms := m.ensureMemberProgress(waiter.uid)
		wms.fightingPointID = pt.pointID
		wms.lastAttackedPointID = pt.pointID
		waiter.reply.Respond(&sspb.CrossEngageMultiRealmPointAck{
			Code:           pb_common.ErrCode_OK,
			Action:         sspb.CrossMultiRealmBattleAction_CROSS_MULTI_REALM_BATTLE_ACTION_JOIN,
			RealmId:        m.realmID,
			PointId:        pt.pointID,
			MonsterGroupId: pt.spec.monsterGroupID,
			ActiveBattleId: pt.activeBattleID,
		}, nil)
	}

	m.host.Touch()
	m.broadcastState()
	ctx.Response(&sspb.CrossBindMultiRealmBattleAck{
		Code:  pb_common.ErrCode_OK,
		State: m.snapshot(),
	}, nil)
}

// onAbortBattle 在战斗创建或入场失败时回滚对应队员的交战占用与预占锁。
func (m *Instance) onAbortBattle(ctx tree.Context, req *sspb.CrossAbortMultiRealmBattleReq) {
	if req == nil || m.host == nil || req.GetRoomId() != m.host.RoomID() {
		ctx.Response(&sspb.CrossAbortMultiRealmBattleAck{Code: pb_common.ErrCode_CROSS_ROOM_NOT_FOUND}, nil)
		return
	}
	ep, ok := kit.EndpointFromProto(req.GetOperator())
	if !ok {
		ctx.Response(&sspb.CrossAbortMultiRealmBattleAck{Code: pb_common.ErrCode_INVALID_CROSS_REQUEST}, nil)
		return
	}
	pt := m.points[req.GetPointId()]
	if pt == nil {
		ctx.Response(&sspb.CrossAbortMultiRealmBattleAck{Code: pb_common.ErrCode_OK}, nil)
		return
	}
	if ms := m.memberStates[ep.UID]; ms != nil && ms.fightingPointID == pt.pointID {
		ms.fightingPointID = 0
	}
	delete(pt.fighters, ep.UID)
	changed := false
	if pt.status == pb_multirealm.MultiRealmPointStatus_MULTI_REALM_POINT_STATUS_ENGAGING && pt.engagingUID == ep.UID {
		m.failPendingJoins(pt, pb_common.ErrCode_BATTLE_CREATE_FAILED)
		pt.status = pb_multirealm.MultiRealmPointStatus_MULTI_REALM_POINT_STATUS_VISIBLE
		pt.engagingUID = 0
		pt.fighters = nil
		changed = true
	} else if pt.status == pb_multirealm.MultiRealmPointStatus_MULTI_REALM_POINT_STATUS_FIGHTING &&
		(req.GetBattleId() == "" || req.GetBattleId() == pt.activeBattleID) && len(pt.fighters) == 0 {
		pt.status = pb_multirealm.MultiRealmPointStatus_MULTI_REALM_POINT_STATUS_VISIBLE
		pt.activeBattleID = ""
		pt.engagingUID = 0
		changed = true
	}
	if changed && m.started {
		m.broadcastState()
	}
	ctx.Response(&sspb.CrossAbortMultiRealmBattleAck{Code: pb_common.ErrCode_OK}, nil)
}

// onSettleBattle 处理多人秘境战斗终局：胜利时推进点位清除、揭雾并向同场参战队员授权一次奖励；失败或平局时释放点位锁。
func (m *Instance) onSettleBattle(ctx tree.Context, req *sspb.CrossSettleMultiRealmBattleReq) {
	if req == nil || m.host == nil || req.GetRoomId() != m.host.RoomID() || !m.started {
		ctx.Response(&sspb.CrossSettleMultiRealmBattleAck{Code: pb_common.ErrCode_CROSS_ROOM_NOT_FOUND}, nil)
		return
	}
	ep, ok := kit.EndpointFromProto(req.GetOperator())
	if !ok || req.GetBattleId() == "" {
		ctx.Response(&sspb.CrossSettleMultiRealmBattleAck{Code: pb_common.ErrCode_INVALID_CROSS_REQUEST}, nil)
		return
	}
	pt := m.points[req.GetPointId()]
	if pt == nil || pt.spec == nil || pt.spec.isChest() {
		ctx.Response(&sspb.CrossSettleMultiRealmBattleAck{Code: pb_common.ErrCode_INVALID_BATTLE_REQUEST}, nil)
		return
	}
	_, isMember := m.host.Member(ep.UID)
	wasFighter := pt.fighters[ep.UID] || pt.engagingUID == ep.UID || pt.winningBattleID == req.GetBattleId()
	if !isMember && !wasFighter {
		ctx.Response(&sspb.CrossSettleMultiRealmBattleAck{Code: pb_common.ErrCode_INVALID_CROSS_REQUEST}, nil)
		return
	}
	if ms := m.memberStates[ep.UID]; ms != nil && ms.fightingPointID == pt.pointID {
		ms.fightingPointID = 0
	}
	m.host.Touch()

	if req.GetOutcome() != pb_battle.BattleOutcome_BATTLE_OUTCOME_ATTACKER_WIN {
		delete(pt.fighters, ep.UID)
		if pt.status != pb_multirealm.MultiRealmPointStatus_MULTI_REALM_POINT_STATUS_CLEARED &&
			(pt.activeBattleID == req.GetBattleId() || len(pt.fighters) == 0) {
			m.failPendingJoins(pt, pb_common.ErrCode_BATTLE_CREATE_FAILED)
			pt.status = pb_multirealm.MultiRealmPointStatus_MULTI_REALM_POINT_STATUS_VISIBLE
			pt.activeBattleID = ""
			pt.engagingUID = 0
			pt.fighters = nil
			for _, ms := range m.memberStates {
				if ms != nil && ms.fightingPointID == pt.pointID {
					ms.fightingPointID = 0
				}
			}
			m.broadcastState()
		}
		ctx.Response(&sspb.CrossSettleMultiRealmBattleAck{
			Code:      pb_common.ErrCode_OK,
			PointName: pt.spec.name,
			State:     m.snapshot(),
		}, nil)
		return
	}

	// 进攻方获胜：首次到达者推进点位清除与迷雾揭开，同场参战队员各自获得一次发奖授权。
	if pt.status != pb_multirealm.MultiRealmPointStatus_MULTI_REALM_POINT_STATUS_CLEARED {
		if pt.activeBattleID != "" && pt.activeBattleID != req.GetBattleId() {
			ctx.Response(&sspb.CrossSettleMultiRealmBattleAck{
				Code:      pb_common.ErrCode_OK,
				PointName: pt.spec.name,
				State:     m.snapshot(),
			}, nil)
			return
		}
		m.failPendingJoins(pt, pb_common.ErrCode_INVALID_BATTLE_REQUEST)
		pt.status = pb_multirealm.MultiRealmPointStatus_MULTI_REALM_POINT_STATUS_CLEARED
		pt.winningBattleID = req.GetBattleId()
		pt.activeBattleID = ""
		pt.engagingUID = 0
		pt.fighters = nil
		for _, ms := range m.memberStates {
			if ms != nil && ms.fightingPointID == pt.pointID {
				ms.fightingPointID = 0
			}
		}
		if pt.rewardedUIDs == nil {
			pt.rewardedUIDs = make(map[uint64]bool)
		}
		pt.rewardedUIDs[ep.UID] = true
		m.revealAround(pt)
		m.broadcastState()
		ctx.Response(&sspb.CrossSettleMultiRealmBattleAck{
			Code:        pb_common.ErrCode_OK,
			GrantReward: pt.spec.rewardID > 0 && pt.spec.rewardCount > 0,
			RewardId:    pt.spec.rewardID,
			RewardCount: pt.spec.rewardCount,
			PointName:   pt.spec.name,
			State:       m.snapshot(),
		}, nil)
		return
	}

	grant := false
	if pt.winningBattleID == req.GetBattleId() && !pt.rewardedUIDs[ep.UID] {
		if pt.rewardedUIDs == nil {
			pt.rewardedUIDs = make(map[uint64]bool)
		}
		pt.rewardedUIDs[ep.UID] = true
		grant = pt.spec.rewardID > 0 && pt.spec.rewardCount > 0
	}
	ctx.Response(&sspb.CrossSettleMultiRealmBattleAck{
		Code:        pb_common.ErrCode_OK,
		GrantReward: grant,
		RewardId:    pt.spec.rewardID,
		RewardCount: pt.spec.rewardCount,
		PointName:   pt.spec.name,
		State:       m.snapshot(),
	}, nil)
}

// onClaimChest 开启已揭雾的秘藏宝箱，将其置为已清理并广播给房内成员。
func (m *Instance) onClaimChest(ctx tree.Context, req *sspb.CrossClaimMultiRealmChestReq) {
	if req == nil {
		ctx.Response(&sspb.CrossClaimMultiRealmChestAck{Code: pb_common.ErrCode_INVALID_CROSS_REQUEST}, nil)
		return
	}
	if _, code := m.checkMemberRequest(req.GetRoomId(), req.GetOperator()); code != pb_common.ErrCode_OK {
		ctx.Response(&sspb.CrossClaimMultiRealmChestAck{Code: code}, nil)
		return
	}
	pt := m.points[req.GetPointId()]
	if pt == nil || pt.spec == nil || !pt.spec.isChest() ||
		pt.status != pb_multirealm.MultiRealmPointStatus_MULTI_REALM_POINT_STATUS_VISIBLE {
		ctx.Response(&sspb.CrossClaimMultiRealmChestAck{Code: pb_common.ErrCode_INVALID_ITEM_STATE}, nil)
		return
	}
	pt.status = pb_multirealm.MultiRealmPointStatus_MULTI_REALM_POINT_STATUS_CLEARED
	m.host.Touch()
	m.broadcastState()
	ctx.Response(&sspb.CrossClaimMultiRealmChestAck{
		Code:        pb_common.ErrCode_OK,
		RewardId:    pt.spec.rewardID,
		RewardCount: pt.spec.rewardCount,
		State:       m.snapshot(),
	}, nil)
}
