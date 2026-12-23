package internal

import (
	"fmt"
	"strings"

	"github.com/gogu-x/gogs/cross/kit"
	"github.com/gogu-x/gogs/cross/multirealm/internal/play"
	"github.com/gogu-x/gogs/cross/room"
	"github.com/gogu-x/gogs/def"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
	"github.com/gogu-x/gogs/pb/cspb/pb_room"
	"github.com/gogu-x/gogs/pb/sspb"
	"github.com/gogu-x/tree"
)

// initRouter 注册多人秘境玩法管理 Actor 支持的生命周期事件、建房、房间码进队、公开队伍查询及底层房间同步路由。
func (m *Manager) initRouter() {
	tree.RegisterFunc(&m.router, (*sspb.Event)(nil), m.OnEvent)
	tree.RegisterFunc(&m.router, (*sspb.CrossEnterMultiRealmReq)(nil), m.OnEnter)
	tree.RegisterFunc(&m.router, (*sspb.CrossJoinMultiRealmByCodeReq)(nil), m.OnJoinByCode)
	tree.RegisterFunc(&m.router, (*sspb.CrossListMultiRealmRoomsReq)(nil), m.OnListRooms)
	tree.RegisterFunc(&m.router, (*room.SnapshotChanged)(nil), m.OnRoomSnapshotChanged)
	tree.RegisterFunc(&m.router, (*room.ActorStopped)(nil), m.OnRoomStopped)

	m.router.SetFallback(func(ctx tree.Context, msg interface{}) {
		ctx.Response(nil, fmt.Errorf("cross multirealm: unsupported message %T", msg))
	})
}

// OnEvent 处理进程开服就绪与停服摘流事件。
func (m *Manager) OnEvent(ctx tree.Context, msg *sspb.Event) {
	m.rooms.HandleEvent(ctx, msg)
}

// OnEnter 校验秘境关卡进入参数与角色资格，调用底层 cross/room 创建单人直开或多人组队房间。
func (m *Manager) OnEnter(ctx tree.Context, req *sspb.CrossEnterMultiRealmReq) {
	if !m.rooms.CanAcceptNew() {
		ctx.Response(&sspb.CrossEnterMultiRealmAck{Code: pb_common.ErrCode_CROSS_UNAVAILABLE}, nil)
		return
	}
	if req == nil || req.GetRealmId() == "" {
		ctx.Response(&sspb.CrossEnterMultiRealmAck{Code: pb_common.ErrCode_INVALID_CROSS_REQUEST}, nil)
		return
	}
	ep, ok := kit.EndpointFromProto(req.GetCreator().GetEndpoint())
	if !ok || req.GetCreator().GetRole() == nil {
		ctx.Response(&sspb.CrossEnterMultiRealmAck{Code: pb_common.ErrCode_INVALID_CROSS_REQUEST}, nil)
		return
	}
	if code := play.ValidateEntry(req.GetRealmId(), req.GetCreator().GetRole()); code != pb_common.ErrCode_OK {
		ctx.Response(&sspb.CrossEnterMultiRealmAck{Code: code}, nil)
		return
	}

	gameplay := play.New(req.GetRealmId(), ep.Source.ServerID, m.singleServerOnly)
	snap, code := m.rooms.Spawn(m.self, room.SpawnSpec{
		PlayKey:       def.PlayKeyMultiRealm,
		StageID:       req.GetRealmId(),
		Mode:          req.GetMode(),
		MaxMembers:    req.GetMaxMembers(),
		PublicRecruit: req.GetMode() == pb_room.RoomMode_ROOM_MODE_TEAM,
		Creator:       req.GetCreator(),
		Gameplay:      gameplay,
	})
	if code != pb_common.ErrCode_OK {
		ctx.Response(&sspb.CrossEnterMultiRealmAck{Code: code}, nil)
		return
	}
	ctx.Response(&sspb.CrossEnterMultiRealmAck{
		Code: pb_common.ErrCode_OK,
		Room: snap,
	}, nil)
}

// OnJoinByCode 按 6 位短房间码解析本节点存活的多人秘境房间并异步转交进队请求。
func (m *Manager) OnJoinByCode(ctx tree.Context, req *sspb.CrossJoinMultiRealmByCodeReq) {
	if req == nil {
		ctx.Response(&sspb.CrossJoinMultiRealmByCodeAck{Code: pb_common.ErrCode_INVALID_CROSS_REQUEST}, nil)
		return
	}
	code := strings.TrimSpace(req.GetRoomCode())
	if code == "" || req.GetMember() == nil {
		ctx.Response(&sspb.CrossJoinMultiRealmByCodeAck{Code: pb_common.ErrCode_INVALID_CROSS_REQUEST}, nil)
		return
	}
	roomID, pid, ok := m.rooms.LookupByCode(code)
	if !ok {
		ctx.Response(&sspb.CrossJoinMultiRealmByCodeAck{Code: pb_common.ErrCode_CROSS_ROOM_NOT_FOUND}, nil)
		return
	}
	reply := ctx.RequestEnvelope()
	if reply == nil {
		return
	}
	joinReq := &sspb.CrossJoinRoomReq{
		RoomId:  roomID,
		PlayKey: def.PlayKeyMultiRealm,
		Member:  req.GetMember(),
	}
	tree.RequestCallback(pid, joinReq, m.self, func(_ tree.Context, value interface{}, err error) {
		if err != nil {
			reply.Respond(&sspb.CrossJoinMultiRealmByCodeAck{Code: pb_common.ErrCode_CROSS_TIMEOUT}, nil)
			return
		}
		ack, valid := value.(*sspb.CrossJoinRoomAck)
		if !valid || ack == nil {
			reply.Respond(&sspb.CrossJoinMultiRealmByCodeAck{Code: pb_common.ErrCode_CROSS_UNAVAILABLE}, nil)
			return
		}
		reply.Respond(&sspb.CrossJoinMultiRealmByCodeAck{
			Code: ack.GetCode(),
			Room: ack.GetRoom(),
		}, nil)
	})
}

// OnListRooms 返回本节点指定秘境关卡下正在公开招募的队伍列表。
func (m *Manager) OnListRooms(ctx tree.Context, req *sspb.CrossListMultiRealmRoomsReq) {
	var realmID string
	var originServer uint32
	if req != nil {
		realmID = req.GetRealmId()
		originServer = req.GetOriginServerId()
	}
	ctx.Response(&sspb.CrossListMultiRealmRoomsAck{
		Code:  pb_common.ErrCode_OK,
		Rooms: m.rooms.ListPublicWaiting(realmID, originServer, m.singleServerOnly),
	}, nil)
}

// OnRoomSnapshotChanged 更新存活房间的招募摘要快照。
func (m *Manager) OnRoomSnapshotChanged(_ tree.Context, msg *room.SnapshotChanged) {
	m.rooms.OnSnapshotChanged(msg)
}

// OnRoomStopped 在单局秘境房间结束时从底层注册表中注销登记。
func (m *Manager) OnRoomStopped(_ tree.Context, msg *room.ActorStopped) {
	m.rooms.OnStopped(msg)
}
