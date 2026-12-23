package contract

import (
	"github.com/gogu-x/gogs/cross/kit"
	"github.com/gogu-x/gogs/pb/cspb/pb_battle"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
	"github.com/gogu-x/gogs/pb/cspb/pb_room"
	"github.com/gogu-x/tree"
	"google.golang.org/protobuf/proto"
)

// Member 表示房间内一名参战玩家的只读快照视图。
type Member struct {
	Endpoint kit.Endpoint
	Name     string
	Ready    bool
	IsLeader bool
	Role     *pb_battle.Role
}

// Host 是底层 RoomActor 暴露给具体玩法（Gameplay）的房间宿主控制接口。
type Host interface {
	RoomID() string
	PlayKey() string
	StageID() string
	Mode() pb_room.RoomMode
	Phase() pb_room.RoomPhase
	LeaderUID() uint64
	Members() []Member
	Member(uid uint64) (Member, bool)
	Touch()
	Broadcast(msg proto.Message) error
	Close(ctx tree.Context)
}

// Gameplay 定义具体玩法（单人或多人）挂载到底层 RoomActor 上的生命周期钩子与局内消息路由。
type Gameplay interface {
	RegisterRoutes(router *tree.Router, host Host)
	ValidateJoin(host Host, candidate Member) pb_common.ErrCode
	OnMemberJoined(ctx tree.Context, host Host, member Member)
	OnStart(ctx tree.Context, host Host) pb_common.ErrCode
	OnMemberLeft(ctx tree.Context, host Host, uid uint64, newLeaderUID uint64)
	OnClose(ctx tree.Context, host Host)
}
