package actor

import (
	"fmt"

	"github.com/gogu-x/gogs/cross/kit"
	"github.com/gogu-x/gogs/cross/room/internal/contract"
	"github.com/gogu-x/gogs/pb/cspb/pb_battle"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
	"github.com/gogu-x/gogs/pb/cspb/pb_room"
	"github.com/gogu-x/gogs/pb/sspb"
	"github.com/gogu-x/tree"
	"github.com/gogu-x/tree/tlog"
	"google.golang.org/protobuf/proto"
)

// registerMessages 注册底层房间席位操作、自动开局信号及所挂载具体玩法的局内消息路由。
func (a *RoomActor) registerMessages() {
	tree.RegisterFunc(&a.router, (*autoStartMsg)(nil), a.onAutoStart)
	tree.RegisterFunc(&a.router, (*sspb.CrossJoinRoomReq)(nil), a.onJoin)
	tree.RegisterFunc(&a.router, (*sspb.CrossLeaveRoomReq)(nil), a.onLeave)
	tree.RegisterFunc(&a.router, (*sspb.CrossSetRoomReadyReq)(nil), a.onSetReady)
	tree.RegisterFunc(&a.router, (*sspb.CrossSetRoomRecruitReq)(nil), a.onSetRecruit)
	tree.RegisterFunc(&a.router, (*sspb.CrossStartRoomReq)(nil), a.onStart)
	tree.RegisterFunc(&a.router, (*sspb.CrossGetRoomReq)(nil), a.onGetRoom)
	tree.RegisterFunc(&a.router, (*idleTimeoutMsg)(nil), a.onIdleTimeout)

	if a.p.Gameplay != nil {
		a.p.Gameplay.RegisterRoutes(&a.router, a)
	}

	a.router.SetFallback(func(ctx tree.Context, msg interface{}) {
		ctx.Response(nil, fmt.Errorf("cross room %s (%s): unsupported message %T", a.p.RoomID, a.p.PlayKey, msg))
	})
}

// onAutoStart 在单人直开模式建房后于本房间邮箱内立即执行玩法的 OnStart 初始化。
func (a *RoomActor) onAutoStart(ctx tree.Context, _ *autoStartMsg) {
	if a.released || a.p.Gameplay == nil {
		return
	}
	if code := a.p.Gameplay.OnStart(ctx, a); code != pb_common.ErrCode_OK {
		if tlog.Log != nil {
			tlog.Log.Warn("[cross/room] 自动开局玩法初始化失败, roomID=%v play=%v code=%v", a.p.RoomID, a.p.PlayKey, code)
		}
		a.broadcastSnapshot()
		a.finish(ctx)
	}
}

// onJoin 校验玩法标识、房间阶段、人数上限与玩法准入钩子后将新成员加入队伍并广播快照。
func (a *RoomActor) onJoin(ctx tree.Context, req *sspb.CrossJoinRoomReq) {
	if a.released || req == nil || req.GetRoomId() != a.p.RoomID {
		ctx.Response(&sspb.CrossJoinRoomAck{Code: pb_common.ErrCode_CROSS_ROOM_NOT_FOUND}, nil)
		return
	}
	if a.p.PlayKey != "" && req.GetPlayKey() != a.p.PlayKey {
		ctx.Response(&sspb.CrossJoinRoomAck{Code: pb_common.ErrCode_INVALID_CROSS_REQUEST}, nil)
		return
	}
	ep, ok := kit.EndpointFromProto(req.GetMember().GetEndpoint())
	if !ok || req.GetMember().GetRole() == nil {
		ctx.Response(&sspb.CrossJoinRoomAck{Code: pb_common.ErrCode_INVALID_CROSS_REQUEST}, nil)
		return
	}
	if idx := a.memberIndex(ep.UID); idx >= 0 {
		a.members[idx].endpoint = ep
		ctx.Response(&sspb.CrossJoinRoomAck{Code: pb_common.ErrCode_ALREADY_IN_CROSS_ROOM, Room: a.snapshot()}, nil)
		return
	}
	if a.phase != pb_room.RoomPhase_ROOM_PHASE_WAITING {
		ctx.Response(&sspb.CrossJoinRoomAck{Code: pb_common.ErrCode_INVALID_CROSS_REQUEST}, nil)
		return
	}
	if uint32(len(a.members)) >= a.maxMembers {
		ctx.Response(&sspb.CrossJoinRoomAck{Code: pb_common.ErrCode_CROSS_ROOM_FULL}, nil)
		return
	}
	clonedRole := proto.Clone(req.GetMember().GetRole()).(*pb_battle.Role)
	candidate := contract.Member{
		Endpoint: ep,
		Name:     req.GetMember().GetName(),
		Ready:    false,
		IsLeader: false,
		Role:     clonedRole,
	}
	if a.p.Gameplay != nil {
		if code := a.p.Gameplay.ValidateJoin(a, candidate); code != pb_common.ErrCode_OK {
			ctx.Response(&sspb.CrossJoinRoomAck{Code: code}, nil)
			return
		}
	}
	a.members = append(a.members, memberSlot{
		endpoint: ep,
		name:     candidate.Name,
		ready:    false,
		role:     clonedRole,
	})
	a.resetIdleTimer()
	a.broadcastSnapshot()
	if a.p.Gameplay != nil {
		a.p.Gameplay.OnMemberJoined(ctx, a, a.toContractMember(&a.members[len(a.members)-1]))
	}
	ctx.Response(&sspb.CrossJoinRoomAck{Code: pb_common.ErrCode_OK, Room: a.snapshot()}, nil)
}

// onLeave 移除离开的成员；若全员离开则销毁房间，若队长离开则顺延移交队长并通知玩法钩子。
func (a *RoomActor) onLeave(ctx tree.Context, req *sspb.CrossLeaveRoomReq) {
	if a.released || req == nil || req.GetRoomId() != a.p.RoomID {
		ctx.Response(&sspb.CrossLeaveRoomAck{Code: pb_common.ErrCode_CROSS_ROOM_NOT_FOUND}, nil)
		return
	}
	ep, ok := kit.EndpointFromProto(req.GetOperator())
	if !ok {
		ctx.Response(&sspb.CrossLeaveRoomAck{Code: pb_common.ErrCode_INVALID_CROSS_REQUEST}, nil)
		return
	}
	idx := a.memberIndex(ep.UID)
	if idx < 0 {
		ctx.Response(&sspb.CrossLeaveRoomAck{Code: pb_common.ErrCode_INVALID_CROSS_REQUEST}, nil)
		return
	}
	a.members = append(a.members[:idx], a.members[idx+1:]...)
	ctx.Response(&sspb.CrossLeaveRoomAck{Code: pb_common.ErrCode_OK, RoomId: a.p.RoomID}, nil)
	if len(a.members) == 0 {
		a.finish(ctx)
		return
	}
	if a.leaderUID == ep.UID {
		a.leaderUID = a.members[0].endpoint.UID
		a.members[0].ready = true
	}
	a.resetIdleTimer()
	a.broadcastSnapshot()
	if a.p.Gameplay != nil {
		a.p.Gameplay.OnMemberLeft(ctx, a, ep.UID, a.leaderUID)
	}
}

// onSetReady 在组队准备阶段更新队员就绪标记并广播房间快照。
func (a *RoomActor) onSetReady(ctx tree.Context, req *sspb.CrossSetRoomReadyReq) {
	if a.released || req == nil || req.GetRoomId() != a.p.RoomID {
		ctx.Response(&sspb.CrossSetRoomReadyAck{Code: pb_common.ErrCode_CROSS_ROOM_NOT_FOUND}, nil)
		return
	}
	if a.phase != pb_room.RoomPhase_ROOM_PHASE_WAITING {
		ctx.Response(&sspb.CrossSetRoomReadyAck{Code: pb_common.ErrCode_INVALID_CROSS_REQUEST}, nil)
		return
	}
	ep, ok := kit.EndpointFromProto(req.GetOperator())
	if !ok {
		ctx.Response(&sspb.CrossSetRoomReadyAck{Code: pb_common.ErrCode_INVALID_CROSS_REQUEST}, nil)
		return
	}
	idx := a.memberIndex(ep.UID)
	if idx < 0 {
		ctx.Response(&sspb.CrossSetRoomReadyAck{Code: pb_common.ErrCode_INVALID_CROSS_REQUEST}, nil)
		return
	}
	ready := req.GetReady()
	if ep.UID == a.leaderUID {
		ready = true
	}
	a.members[idx].ready = ready
	a.resetIdleTimer()
	a.broadcastSnapshot()
	ctx.Response(&sspb.CrossSetRoomReadyAck{Code: pb_common.ErrCode_OK, Room: a.snapshot()}, nil)
}

// onSetRecruit 在组队准备阶段由队长切换房间是否公开展示招募。
func (a *RoomActor) onSetRecruit(ctx tree.Context, req *sspb.CrossSetRoomRecruitReq) {
	if a.released || req == nil || req.GetRoomId() != a.p.RoomID {
		ctx.Response(&sspb.CrossSetRoomRecruitAck{Code: pb_common.ErrCode_CROSS_ROOM_NOT_FOUND}, nil)
		return
	}
	if a.phase != pb_room.RoomPhase_ROOM_PHASE_WAITING || a.p.Mode != pb_room.RoomMode_ROOM_MODE_TEAM {
		ctx.Response(&sspb.CrossSetRoomRecruitAck{Code: pb_common.ErrCode_INVALID_CROSS_REQUEST}, nil)
		return
	}
	ep, ok := kit.EndpointFromProto(req.GetOperator())
	if !ok || ep.UID != a.leaderUID {
		ctx.Response(&sspb.CrossSetRoomRecruitAck{Code: pb_common.ErrCode_INVALID_CROSS_REQUEST}, nil)
		return
	}
	a.publicRecruit = req.GetPublicRecruit()
	a.resetIdleTimer()
	a.broadcastSnapshot()
	ctx.Response(&sspb.CrossSetRoomRecruitAck{Code: pb_common.ErrCode_OK, Room: a.snapshot()}, nil)
}

// onStart 校验队长身份与全体就绪状态，将房间切换到进行阶段并执行挂载玩法的 OnStart 钩子。
func (a *RoomActor) onStart(ctx tree.Context, req *sspb.CrossStartRoomReq) {
	if a.released || req == nil || req.GetRoomId() != a.p.RoomID {
		ctx.Response(&sspb.CrossStartRoomAck{Code: pb_common.ErrCode_CROSS_ROOM_NOT_FOUND}, nil)
		return
	}
	if a.phase != pb_room.RoomPhase_ROOM_PHASE_WAITING {
		ctx.Response(&sspb.CrossStartRoomAck{Code: pb_common.ErrCode_INVALID_CROSS_REQUEST}, nil)
		return
	}
	ep, ok := kit.EndpointFromProto(req.GetOperator())
	if !ok || ep.UID != a.leaderUID {
		ctx.Response(&sspb.CrossStartRoomAck{Code: pb_common.ErrCode_INVALID_CROSS_REQUEST}, nil)
		return
	}
	for i := range a.members {
		if a.members[i].endpoint.UID != a.leaderUID && !a.members[i].ready {
			ctx.Response(&sspb.CrossStartRoomAck{Code: pb_common.ErrCode_INVALID_CROSS_REQUEST}, nil)
			return
		}
	}
	a.phase = pb_room.RoomPhase_ROOM_PHASE_PLAYING
	if a.p.Gameplay != nil {
		if code := a.p.Gameplay.OnStart(ctx, a); code != pb_common.ErrCode_OK {
			a.phase = pb_room.RoomPhase_ROOM_PHASE_WAITING
			ctx.Response(&sspb.CrossStartRoomAck{Code: code}, nil)
			return
		}
	}
	a.resetIdleTimer()
	a.broadcastSnapshot()
	ctx.Response(&sspb.CrossStartRoomAck{Code: pb_common.ErrCode_OK, Room: a.snapshot()}, nil)
}

// onGetRoom 向房内成员返回最新公共状态快照，并在重连时刷新其归属节点路由。
func (a *RoomActor) onGetRoom(ctx tree.Context, req *sspb.CrossGetRoomReq) {
	if a.released || req == nil || req.GetRoomId() != a.p.RoomID {
		ctx.Response(&sspb.CrossGetRoomAck{Code: pb_common.ErrCode_CROSS_ROOM_NOT_FOUND}, nil)
		return
	}
	ep, ok := kit.EndpointFromProto(req.GetOperator())
	if !ok {
		ctx.Response(&sspb.CrossGetRoomAck{Code: pb_common.ErrCode_INVALID_CROSS_REQUEST}, nil)
		return
	}
	idx := a.memberIndex(ep.UID)
	if idx < 0 {
		ctx.Response(&sspb.CrossGetRoomAck{Code: pb_common.ErrCode_INVALID_CROSS_REQUEST}, nil)
		return
	}
	a.members[idx].endpoint = ep
	ctx.Response(&sspb.CrossGetRoomAck{Code: pb_common.ErrCode_OK, Room: a.snapshot()}, nil)
}

// onIdleTimeout 在房间长期无有效交互时广播关闭状态并回收房间 Actor。
func (a *RoomActor) onIdleTimeout(ctx tree.Context, _ *idleTimeoutMsg) {
	if a.released {
		return
	}
	if tlog.Log != nil {
		tlog.Log.Info("[cross/room] 房间空闲超时回收, roomID=%v play=%v", a.p.RoomID, a.p.PlayKey)
	}
	a.phase = pb_room.RoomPhase_ROOM_PHASE_FINISHED
	a.broadcastSnapshot()
	a.finish(ctx)
}
