package ctl_multirealm

import (
	"github.com/gogu-x/gogs/def"
	"github.com/gogu-x/gogs/game/play/internal/core"
	"github.com/gogu-x/gogs/game/play/internal/ctl/ctl_assets"
	"github.com/gogu-x/gogs/game/play/internal/logic/multirealm"
	"github.com/gogu-x/gogs/game/play/internal/logic/room"
	"github.com/gogu-x/gogs/ipb"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
	"github.com/gogu-x/gogs/pb/cspb/pb_multirealm"
	"github.com/gogu-x/gogs/pb/sspb"
	"github.com/gogu-x/tree"
)

// Register 注册多人秘境玩法的客户端消息入口（进入关卡、加入队伍、查询公开队伍、查询局内地图与开启秘藏）。
func Register(actor *core.PlayerActor) {
	core.RegisterPlayerMsg(actor, (*pb_multirealm.EnterMultiRealmReq)(nil), OnEnter)
	core.RegisterPlayerMsg(actor, (*pb_multirealm.JoinMultiRealmReq)(nil), OnJoin)
	core.RegisterPlayerMsg(actor, (*pb_multirealm.ListMultiRealmRoomsReq)(nil), OnListRooms)
	core.RegisterPlayerMsg(actor, (*pb_multirealm.GetMultiRealmStateReq)(nil), OnGetState)
	core.RegisterPlayerMsg(actor, (*pb_multirealm.ClaimMultiRealmChestReq)(nil), OnClaimChest)
}

// OnEnter 校验玩家关卡条件与单人/组队选择，驱动跨服多人秘境模块创建底层房间（单人自动开局，组队进入准备）。
func OnEnter(ctx *core.Context, req *pb_multirealm.EnterMultiRealmReq) {
	uid := ctx.PlayerID()
	call, code := multirealm.BuildEnterCall(ctx.GetPlayer(), req)
	if code != pb_common.ErrCode_OK {
		ctx.CastPlayerMsg(uid, &pb_multirealm.EnterMultiRealmAck{Code: code})
		return
	}
	reply := ipb.SessionReply(uid, ctx.SessionGeneration())
	if !ctx.CastCall(def.CrossClient, call, func(_ tree.Context, value interface{}, err error) {
		if err != nil {
			reply(&pb_multirealm.EnterMultiRealmAck{Code: room.MapCallError(err)})
			return
		}
		ack, ok := value.(*sspb.CrossEnterMultiRealmAck)
		if !ok || ack == nil {
			reply(&pb_multirealm.EnterMultiRealmAck{Code: pb_common.ErrCode_CROSS_ROOM_CREATE_FAILED})
			return
		}
		reply(&pb_multirealm.EnterMultiRealmAck{Code: ack.GetCode(), Room: ack.GetRoom()})
	}) {
		ctx.CastPlayerMsg(uid, &pb_multirealm.EnterMultiRealmAck{Code: pb_common.ErrCode_CROSS_UNAVAILABLE})
	}
}

// OnJoin 经本服多人秘境逻辑校验玩家资格后按自路由房间编号直连或按 6 位房间码跨节点检索入队。
func OnJoin(ctx *core.Context, req *pb_multirealm.JoinMultiRealmReq) {
	uid := ctx.PlayerID()
	call, code := multirealm.BuildJoinCall(ctx.GetPlayer(), req)
	if code != pb_common.ErrCode_OK {
		ctx.CastPlayerMsg(uid, &pb_multirealm.JoinMultiRealmAck{Code: code})
		return
	}
	reply := ipb.SessionReply(uid, ctx.SessionGeneration())
	if !ctx.CastCall(def.CrossClient, call, func(_ tree.Context, value interface{}, err error) {
		if err != nil {
			reply(&pb_multirealm.JoinMultiRealmAck{Code: room.MapCallError(err)})
			return
		}
		if ack, ok := value.(*sspb.CrossJoinRoomAck); ok && ack != nil {
			reply(&pb_multirealm.JoinMultiRealmAck{Code: ack.GetCode(), Room: ack.GetRoom()})
			return
		}
		reply(multirealm.MergeJoinByCodeResult(value))
	}) {
		ctx.CastPlayerMsg(uid, &pb_multirealm.JoinMultiRealmAck{Code: pb_common.ErrCode_CROSS_UNAVAILABLE})
	}
}

// OnListRooms 查询同关卡正在公开招募的多人秘境队伍列表。
func OnListRooms(ctx *core.Context, req *pb_multirealm.ListMultiRealmRoomsReq) {
	uid := ctx.PlayerID()
	call := multirealm.BuildListRoomsCall(req)
	reply := ipb.SessionReply(uid, ctx.SessionGeneration())
	if !ctx.CastCall(def.CrossClient, call, func(_ tree.Context, value interface{}, err error) {
		if err != nil {
			reply(&pb_multirealm.ListMultiRealmRoomsAck{Code: room.MapCallError(err)})
			return
		}
		reply(&pb_multirealm.ListMultiRealmRoomsAck{
			Code:  pb_common.ErrCode_OK,
			Rooms: multirealm.MergeListedRooms(value),
		})
	}) {
		ctx.CastPlayerMsg(uid, &pb_multirealm.ListMultiRealmRoomsAck{Code: pb_common.ErrCode_CROSS_UNAVAILABLE})
	}
}

// OnGetState 直连玩家所在的秘境房间 Actor 查询公共地图状态。
func OnGetState(ctx *core.Context, req *pb_multirealm.GetMultiRealmStateReq) {
	uid := ctx.PlayerID()
	call, code := multirealm.BuildGetStateCall(uid, req)
	if code != pb_common.ErrCode_OK {
		ctx.CastPlayerMsg(uid, &pb_multirealm.GetMultiRealmStateAck{Code: code})
		return
	}
	reply := ipb.SessionReply(uid, ctx.SessionGeneration())
	if !ctx.CastCall(def.CrossClient, call, func(_ tree.Context, value interface{}, err error) {
		if err != nil {
			reply(&pb_multirealm.GetMultiRealmStateAck{Code: room.MapCallError(err)})
			return
		}
		ack, ok := value.(*sspb.CrossGetMultiRealmStateAck)
		if !ok || ack == nil {
			reply(&pb_multirealm.GetMultiRealmStateAck{Code: pb_common.ErrCode_CROSS_UNAVAILABLE})
			return
		}
		reply(&pb_multirealm.GetMultiRealmStateAck{Code: ack.GetCode(), State: ack.GetState()})
	}) {
		ctx.CastPlayerMsg(uid, &pb_multirealm.GetMultiRealmStateAck{Code: pb_common.ErrCode_CROSS_UNAVAILABLE})
	}
}

// OnClaimChest 向跨服秘境房间申请开启秘藏宝箱，成功后在本服发放物品并同步资产。
func OnClaimChest(ctx *core.Context, req *pb_multirealm.ClaimMultiRealmChestReq) {
	uid := ctx.PlayerID()
	call, code := multirealm.BuildClaimChestCall(uid, req)
	if code != pb_common.ErrCode_OK {
		ctx.CastPlayerMsg(uid, &pb_multirealm.ClaimMultiRealmChestAck{
			Code:    code,
			RoomId:  req.GetRoomId(),
			PointId: req.GetPointId(),
		})
		return
	}
	actor := ctx.Actor
	roomID := req.GetRoomId()
	pointID := req.GetPointId()
	reply := ipb.SessionReply(uid, ctx.SessionGeneration())
	if !ctx.CastCall(def.CrossClient, call, func(cbTree tree.Context, value interface{}, err error) {
		if err != nil {
			reply(&pb_multirealm.ClaimMultiRealmChestAck{
				Code:    room.MapCallError(err),
				RoomId:  roomID,
				PointId: pointID,
			})
			return
		}
		ack, ok := value.(*sspb.CrossClaimMultiRealmChestAck)
		if !ok || ack == nil {
			reply(&pb_multirealm.ClaimMultiRealmChestAck{
				Code:    pb_common.ErrCode_CROSS_UNAVAILABLE,
				RoomId:  roomID,
				PointId: pointID,
			})
			return
		}
		resCode := ack.GetCode()
		if resCode == pb_common.ErrCode_OK && ack.GetRewardId() > 0 && ack.GetRewardCount() > 0 && actor != nil {
			cbCtx := &core.Context{Actor: actor, TreeCtx: cbTree}
			resCode = multirealm.GrantReward(cbCtx.GetPlayer(), ack.GetRewardId(), ack.GetRewardCount())
			if resCode == pb_common.ErrCode_OK {
				ctl_assets.PushChanges(cbCtx)
			}
		}
		reply(&pb_multirealm.ClaimMultiRealmChestAck{
			Code:        resCode,
			RoomId:      roomID,
			PointId:     pointID,
			RewardId:    ack.GetRewardId(),
			RewardCount: ack.GetRewardCount(),
			State:       ack.GetState(),
		})
	}) {
		ctx.CastPlayerMsg(uid, &pb_multirealm.ClaimMultiRealmChestAck{
			Code:    pb_common.ErrCode_CROSS_UNAVAILABLE,
			RoomId:  roomID,
			PointId: pointID,
		})
	}
}
