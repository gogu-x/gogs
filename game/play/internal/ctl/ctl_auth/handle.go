package ctl_auth

import (
	"github.com/gogu-x/gogs/game/play/internal/core"
	"github.com/gogu-x/gogs/game/play/internal/ctl/ctl_assets"
	"github.com/gogu-x/gogs/pb/cspb/pb_auth"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
	"github.com/gogu-x/gogs/pb/cspb/pb_gateway"
	"github.com/gogu-x/tree/comm"
	"github.com/gogu-x/tree/tlog"
)

// Register 注册登录和心跳消息。
func Register(actor *core.PlayerActor) {
	core.RegisterSysMsg(actor, (*pb_auth.LoginGameReq)(nil), OnLogin)
	core.RegisterPlayerMsg(actor, (*pb_gateway.HeartbeatReq)(nil), OnHeartbeat)
}

// OnLogin 校验登录 UID，触发登录事件，返回登录结果并推送全量资源，失败时只返回错误码。
func OnLogin(ctx *core.Context, req *pb_auth.LoginGameReq) {
	playerID := ctx.PlayerID()
	if uid := req.GetUID(); uid == 0 || uid != playerID {
		tlog.Log.Error("[ctl_auth/OnLogin] 登录 UID 校验失败, pid=%v requestUID=%v", playerID, uid)
		ctx.CastPlayerMsg(playerID, &pb_auth.LoginGameAck{Code: pb_common.ErrCode_PARAM})
		return
	}
	arg := comm.NewArg()
	arg.Set("playerId", playerID)
	ctx.Emit(core.PlayerOnLogin, arg)
	if !ctx.CastPlayerMsg(playerID, &pb_auth.LoginGameAck{Code: pb_common.ErrCode_OK, Uid: playerID, ServerTime: serverTime()}) {
		tlog.Log.Error("[ctl_auth/OnLogin] 登录响应投递失败, pid=%v", playerID)
	}
	ctl_assets.PushAll(ctx)
	tlog.Log.Info("[ctl_auth/OnLogin] 玩家登录完成, pid=%v", playerID)
}

// OnHeartbeat 把玩家所在区服的最新游戏时间回给当前会话。
func OnHeartbeat(ctx *core.Context, _ *pb_gateway.HeartbeatReq) {
	uid := ctx.PlayerID()
	if !ctx.CastPlayerMsg(uid, &pb_gateway.HeartbeatAck{ServerTime: serverTime()}) {
		tlog.Log.Error("[ctl_auth/OnHeartbeat] 心跳响应投递失败, pid=%v", uid)
	}
}

// serverTime 采样当前区服游戏时间和时区，供登录和心跳回包共用。
func serverTime() *pb_common.ServerTime {
	now := comm.Now()
	_, offset := now.Zone()
	return &pb_common.ServerTime{UnixMs: now.UnixMilli(), UtcOffsetMinutes: int32(offset / 60)}
}
