package ctl_room

import (
	"github.com/gogu-x/gogs/def"
	"github.com/gogu-x/gogs/game/play/internal/core"
	"github.com/gogu-x/gogs/game/play/internal/logic/room"
	"github.com/gogu-x/gogs/ipb"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
	"github.com/gogu-x/gogs/pb/cspb/pb_room"
	"github.com/gogu-x/gogs/pb/sspb"
	"github.com/gogu-x/tree"
)

// Register 注册玩家进入具体玩法房间后的通用席位操作消息（建房与进房必须走具体玩法入口）。
func Register(actor *core.PlayerActor) {
	core.RegisterPlayerMsg(actor, (*pb_room.LeaveRoomReq)(nil), OnLeaveRoom)
	core.RegisterPlayerMsg(actor, (*pb_room.SetRoomReadyReq)(nil), OnSetReady)
	core.RegisterPlayerMsg(actor, (*pb_room.SetRoomRecruitReq)(nil), OnSetRecruit)
	core.RegisterPlayerMsg(actor, (*pb_room.StartRoomReq)(nil), OnStartRoom)
	core.RegisterPlayerMsg(actor, (*pb_room.GetRoomReq)(nil), OnGetRoom)
}

// OnLeaveRoom 请求离开当前所在的玩法房间。
func OnLeaveRoom(ctx *core.Context, req *pb_room.LeaveRoomReq) {
	uid := ctx.PlayerID()
	call, code := room.BuildLeaveCall(uid, req)
	if code != pb_common.ErrCode_OK {
		ctx.CastPlayerMsg(uid, &pb_room.LeaveRoomAck{Code: code})
		return
	}
	reply := ipb.SessionReply(uid, ctx.SessionGeneration())
	if !ctx.CastCall(def.CrossClient, call, func(_ tree.Context, value interface{}, err error) {
		if err != nil {
			reply(&pb_room.LeaveRoomAck{Code: room.MapCallError(err)})
			return
		}
		ack, ok := value.(*sspb.CrossLeaveRoomAck)
		if !ok || ack == nil {
			reply(&pb_room.LeaveRoomAck{Code: pb_common.ErrCode_CROSS_UNAVAILABLE})
			return
		}
		reply(&pb_room.LeaveRoomAck{Code: ack.GetCode(), RoomId: ack.GetRoomId()})
	}) {
		ctx.CastPlayerMsg(uid, &pb_room.LeaveRoomAck{Code: pb_common.ErrCode_CROSS_UNAVAILABLE})
	}
}

// OnSetReady 请求更新玩家在组队准备阶段的就绪状态。
func OnSetReady(ctx *core.Context, req *pb_room.SetRoomReadyReq) {
	uid := ctx.PlayerID()
	call, code := room.BuildSetReadyCall(uid, req)
	if code != pb_common.ErrCode_OK {
		ctx.CastPlayerMsg(uid, &pb_room.SetRoomReadyAck{Code: code})
		return
	}
	reply := ipb.SessionReply(uid, ctx.SessionGeneration())
	if !ctx.CastCall(def.CrossClient, call, func(_ tree.Context, value interface{}, err error) {
		if err != nil {
			reply(&pb_room.SetRoomReadyAck{Code: room.MapCallError(err)})
			return
		}
		ack, ok := value.(*sspb.CrossSetRoomReadyAck)
		if !ok || ack == nil {
			reply(&pb_room.SetRoomReadyAck{Code: pb_common.ErrCode_CROSS_UNAVAILABLE})
			return
		}
		reply(&pb_room.SetRoomReadyAck{Code: ack.GetCode(), Room: ack.GetRoom()})
	}) {
		ctx.CastPlayerMsg(uid, &pb_room.SetRoomReadyAck{Code: pb_common.ErrCode_CROSS_UNAVAILABLE})
	}
}

// OnStartRoom 转发组队准备阶段队长发起的开局请求。
func OnStartRoom(ctx *core.Context, req *pb_room.StartRoomReq) {
	uid := ctx.PlayerID()
	call, code := room.BuildStartCall(uid, req)
	if code != pb_common.ErrCode_OK {
		ctx.CastPlayerMsg(uid, &pb_room.StartRoomAck{Code: code})
		return
	}
	reply := ipb.SessionReply(uid, ctx.SessionGeneration())
	if !ctx.CastCall(def.CrossClient, call, func(_ tree.Context, value interface{}, err error) {
		if err != nil {
			reply(&pb_room.StartRoomAck{Code: room.MapCallError(err)})
			return
		}
		ack, ok := value.(*sspb.CrossStartRoomAck)
		if !ok || ack == nil {
			reply(&pb_room.StartRoomAck{Code: pb_common.ErrCode_CROSS_UNAVAILABLE})
			return
		}
		reply(&pb_room.StartRoomAck{Code: ack.GetCode(), Room: ack.GetRoom()})
	}) {
		ctx.CastPlayerMsg(uid, &pb_room.StartRoomAck{Code: pb_common.ErrCode_CROSS_UNAVAILABLE})
	}
}

// OnGetRoom 查询指定房间当前的成员与阶段快照。
func OnGetRoom(ctx *core.Context, req *pb_room.GetRoomReq) {
	uid := ctx.PlayerID()
	call, code := room.BuildGetRoomCall(uid, req)
	if code != pb_common.ErrCode_OK {
		ctx.CastPlayerMsg(uid, &pb_room.GetRoomAck{Code: code})
		return
	}
	reply := ipb.SessionReply(uid, ctx.SessionGeneration())
	if !ctx.CastCall(def.CrossClient, call, func(_ tree.Context, value interface{}, err error) {
		if err != nil {
			reply(&pb_room.GetRoomAck{Code: room.MapCallError(err)})
			return
		}
		ack, ok := value.(*sspb.CrossGetRoomAck)
		if !ok || ack == nil {
			reply(&pb_room.GetRoomAck{Code: pb_common.ErrCode_CROSS_UNAVAILABLE})
			return
		}
		reply(&pb_room.GetRoomAck{Code: ack.GetCode(), Room: ack.GetRoom()})
	}) {
		ctx.CastPlayerMsg(uid, &pb_room.GetRoomAck{Code: pb_common.ErrCode_CROSS_UNAVAILABLE})
	}
}

// OnSetRecruit 转发队长切换房间公开招募展示状态的请求。
func OnSetRecruit(ctx *core.Context, req *pb_room.SetRoomRecruitReq) {
	uid := ctx.PlayerID()
	call, code := room.BuildSetRecruitCall(uid, req)
	if code != pb_common.ErrCode_OK {
		ctx.CastPlayerMsg(uid, &pb_room.SetRoomRecruitAck{Code: code})
		return
	}
	reply := ipb.SessionReply(uid, ctx.SessionGeneration())
	if !ctx.CastCall(def.CrossClient, call, func(_ tree.Context, value interface{}, err error) {
		if err != nil {
			reply(&pb_room.SetRoomRecruitAck{Code: room.MapCallError(err)})
			return
		}
		ack, ok := value.(*sspb.CrossSetRoomRecruitAck)
		if !ok || ack == nil {
			reply(&pb_room.SetRoomRecruitAck{Code: pb_common.ErrCode_CROSS_UNAVAILABLE})
			return
		}
		reply(&pb_room.SetRoomRecruitAck{Code: ack.GetCode(), Room: ack.GetRoom()})
	}) {
		ctx.CastPlayerMsg(uid, &pb_room.SetRoomRecruitAck{Code: pb_common.ErrCode_CROSS_UNAVAILABLE})
	}
}
