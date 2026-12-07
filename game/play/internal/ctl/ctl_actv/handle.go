package ctl_actv

import (
	"github.com/gogu-x/gogs/def"
	"github.com/gogu-x/gogs/game/play/internal/core"
	"github.com/gogu-x/gogs/pb/cspb/pb_actv"
)

// Register 把活动客户端请求转发到活动 Actor 处理。
func Register(actor *core.PlayerActor) {
	core.ForwardPlayerMsg(actor, (*pb_actv.GetActvListReq)(nil), def.ActorActv)
	core.ForwardPlayerMsg(actor, (*pb_actv.GetProgressReq)(nil), def.ActorActv)
	core.ForwardPlayerMsg(actor, (*pb_actv.ClaimRewardReq)(nil), def.ActorActv)
	core.ForwardPlayerMsg(actor, (*pb_actv.GetSevenDayLoginReq)(nil), def.ActorActv)
	core.ForwardPlayerMsg(actor, (*pb_actv.GetActvShopReq)(nil), def.ActorActv)
	core.ForwardPlayerMsg(actor, (*pb_actv.RefreshActvShopReq)(nil), def.ActorActv)
	core.ForwardPlayerMsg(actor, (*pb_actv.BuyActvShopReq)(nil), def.ActorActv)
	core.ForwardPlayerMsg(actor, (*pb_actv.GetTaskLotteryReq)(nil), def.ActorActv)
	core.ForwardPlayerMsg(actor, (*pb_actv.ClaimActvTaskReq)(nil), def.ActorActv)
	core.ForwardPlayerMsg(actor, (*pb_actv.DrawActvReq)(nil), def.ActorActv)
}
