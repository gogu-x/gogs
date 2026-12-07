package ctl_guild

import (
	"github.com/gogu-x/gogs/def"
	"github.com/gogu-x/gogs/game/play/internal/core"
	"github.com/gogu-x/gogs/ipb"
	"github.com/gogu-x/gogs/pb/cspb/pb_guild"
	"github.com/gogu-x/tree"
	"github.com/gogu-x/tree/comm"
	"github.com/gogu-x/tree/tlog"
)

// Register 注册联盟请求转发和联盟归属更新消息。
func Register(actor *core.PlayerActor) {
	core.ForwardPlayerMsg(actor, (*pb_guild.CreateGuildReq)(nil), def.Guild)
	core.ForwardPlayerMsg(actor, (*pb_guild.JoinGuildReq)(nil), def.Guild)
	core.ForwardPlayerMsg(actor, (*pb_guild.LeaveGuildReq)(nil), def.Guild)
	core.ForwardPlayerMsg(actor, (*pb_guild.GetGuildReq)(nil), def.Guild)
	core.RegisterSysMsg(actor, (*ipb.PlayerGuildMembership)(nil), OnMembership)
}

// RegisterEvent 注册联盟模块监听的玩家业务事件。
func RegisterEvent(actor *core.PlayerActor) {
	actor.OnEvent(core.PlayerOnLogin, OnLogin, 0)
}

// OnLogin 登录时向联盟成员索引请求同步当前玩家的联盟编号。
func OnLogin(actor *core.PlayerActor, _ *comm.Arg) {
	uid := actor.UID
	guildPID, ok := tree.Lookup(def.Guild)
	if !ok || !tree.TrySend(guildPID, &ipb.SyncPlayerGuild{UID: uid}) {
		tlog.Log.Error("[ctl_guild/OnLogin] 联盟归属同步请求未投递, pid=%v", uid)
	}
}

// OnMembership 校验联盟归属消息属于当前玩家后更新所属联盟编号。
func OnMembership(ctx *core.Context, message *ipb.PlayerGuildMembership) {
	current := ctx.GetPlayer()
	uid := message.GetUID()
	if uid == 0 || current.GetUID() != uid {
		tlog.Log.Error("[ctl_guild/OnMembership] 联盟归属与当前玩家不匹配, pid=%v messageUID=%v", ctx.PlayerID(), uid)
		return
	}
	before, guildID := current.GetGuildID(), message.GetGuildID()
	if current.SetGuildID(guildID) {
		tlog.Log.Info("[ctl_guild/OnMembership] 玩家联盟归属已更新, pid=%v before=%v after=%v", uid, before, guildID)
	}
}
