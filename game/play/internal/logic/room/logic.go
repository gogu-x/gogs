package room

import (
	"context"
	"errors"

	"github.com/gogu-x/gogs/conf"
	"github.com/gogu-x/gogs/def"
	"github.com/gogu-x/gogs/game/cross"
	"github.com/gogu-x/gogs/game/play/internal/logic/combat"
	"github.com/gogu-x/gogs/game/play/internal/player"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
	"github.com/gogu-x/gogs/pb/cspb/pb_room"
	"github.com/gogu-x/gogs/pb/sspb"
	"github.com/gogu-x/tree"
)

// BuildEndpoint 使用当前 Game 进程的区服与节点标识组装玩家跨服回投定位。
func BuildEndpoint(uid uint64) *sspb.CrossPlayerEndpoint {
	return &sspb.CrossPlayerEndpoint{
		Uid:      uid,
		ServerId: uint32(conf.ServerID),
		NodeId:   uint32(conf.NodeId),
	}
}

// BuildMemberProfile 从玩家内存数据组装权威角色战斗快照与跨服入房档案（供各具体玩法建房/进房共用）。
func BuildMemberProfile(p *player.Player) (*sspb.CrossMemberProfile, pb_common.ErrCode) {
	if p == nil || p.GetUID() == 0 {
		return nil, pb_common.ErrCode_INVALID_CROSS_REQUEST
	}
	role, code := combat.BuildRole(p)
	if code != pb_common.ErrCode_OK {
		return nil, code
	}
	return &sspb.CrossMemberProfile{
		Endpoint: BuildEndpoint(p.GetUID()),
		Name:     p.Name,
		Role:     role,
	}, pb_common.ErrCode_OK
}

// BuildLeaveCall 校验房间路由并构造退房请求。
func BuildLeaveCall(uid uint64, req *pb_room.LeaveRoomReq) (*cross.CallRoom, pb_common.ErrCode) {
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
		Message: &sspb.CrossLeaveRoomReq{
			RoomId:   roomID,
			Operator: BuildEndpoint(uid),
		},
	}, pb_common.ErrCode_OK
}

// BuildSetReadyCall 校验房间路由并构造切换准备状态请求。
func BuildSetReadyCall(uid uint64, req *pb_room.SetRoomReadyReq) (*cross.CallRoom, pb_common.ErrCode) {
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
		Message: &sspb.CrossSetRoomReadyReq{
			RoomId:   roomID,
			Operator: BuildEndpoint(uid),
			Ready:    req.GetReady(),
		},
	}, pb_common.ErrCode_OK
}

// BuildStartCall 校验房间路由并构造队长发起开局请求。
func BuildStartCall(uid uint64, req *pb_room.StartRoomReq) (*cross.CallRoom, pb_common.ErrCode) {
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
		Message: &sspb.CrossStartRoomReq{
			RoomId:   roomID,
			Operator: BuildEndpoint(uid),
		},
	}, pb_common.ErrCode_OK
}

// BuildGetRoomCall 校验房间路由并构造查询房间成员快照请求。
func BuildGetRoomCall(uid uint64, req *pb_room.GetRoomReq) (*cross.CallRoom, pb_common.ErrCode) {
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
		Message: &sspb.CrossGetRoomReq{
			RoomId:   roomID,
			Operator: BuildEndpoint(uid),
		},
	}, pb_common.ErrCode_OK
}

// BuildSetRecruitCall 校验房间路由并构造队长切换房间公开招募状态的请求。
func BuildSetRecruitCall(uid uint64, req *pb_room.SetRoomRecruitReq) (*cross.CallRoom, pb_common.ErrCode) {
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
		Message: &sspb.CrossSetRoomRecruitReq{
			RoomId:        roomID,
			Operator:      BuildEndpoint(uid),
			PublicRecruit: req.GetPublicRecruit(),
		},
	}, pb_common.ErrCode_OK
}

// MapCallError 将跨服传输或选点错误映射为客户端公开错误码。
func MapCallError(err error) pb_common.ErrCode {
	switch {
	case err == nil:
		return pb_common.ErrCode_OK
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, tree.ErrTimeout):
		return pb_common.ErrCode_CROSS_TIMEOUT
	case errors.Is(err, cross.ErrInvalidRequest):
		return pb_common.ErrCode_INVALID_CROSS_REQUEST
	case errors.Is(err, cross.ErrUnavailable):
		return pb_common.ErrCode_CROSS_UNAVAILABLE
	default:
		return pb_common.ErrCode_CROSS_UNAVAILABLE
	}
}
