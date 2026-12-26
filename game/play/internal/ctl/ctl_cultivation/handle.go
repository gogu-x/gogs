package ctl_cultivation

import (
	"github.com/gogu-x/gogs/def"
	"github.com/gogu-x/gogs/game/play/internal/core"
	"github.com/gogu-x/gogs/game/play/internal/ctl/ctl_assets"
	"github.com/gogu-x/gogs/game/play/internal/logic/cultivation"
	"github.com/gogu-x/gogs/game/play/internal/logic/ladder"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_cultivation"
	"github.com/gogu-x/tree"
	"github.com/gogu-x/tree/comm"
	"github.com/gogu-x/tree/tlog"
)

// Register 注册修炼模块的全部客户端消息。
func Register(actor *core.PlayerActor) {
	core.RegisterPlayerMsg(actor, (*pb.GetCultivationReq)(nil), OnGetCultivation)
	core.RegisterPlayerMsg(actor, (*pb.UseCultivationPillReq)(nil), OnUsePill)
	core.RegisterPlayerMsg(actor, (*pb.CultivationBreakthroughReq)(nil), OnBreakthrough)
}

// OnGetCultivation 结算离线修为后返回修炼数据，失败时只返回错误码。
func OnGetCultivation(ctx *core.Context, req *pb.GetCultivationReq) {
	uid := ctx.PlayerID()
	p := ctx.GetPlayer()
	ack := &pb.GetCultivationAck{RequestId: req.GetRequestId()}
	if ack.Code = cultivation.Settle(p, comm.Now()); ack.Code != pb_common.ErrCode_OK {
		tlog.Log.Error("[ctl_cultivation/OnGetCultivation] 修炼结算失败, pid=%v code=%v", uid, ack.Code)
		ctx.CastPlayerMsg(uid, ack)
		return
	}
	ack.Data = cultivation.BuildData(p)
	ctx.CastPlayerMsg(uid, ack)
}

// OnUsePill 结算修为后校验并服用一枚丹药，成功时返回修炼数据并推送丹药变化，失败时只返回错误码。
func OnUsePill(ctx *core.Context, req *pb.UseCultivationPillReq) {
	uid := ctx.PlayerID()
	p := ctx.GetPlayer()
	now := comm.Now()
	pillID := req.GetPillId()
	ack := &pb.UseCultivationPillAck{RequestId: req.GetRequestId()}
	if ack.Code = cultivation.UsePill(p, pillID, now); ack.Code != pb_common.ErrCode_OK {
		tlog.Log.Error("[ctl_cultivation/OnUsePill] 服丹校验失败, pid=%v pill=%v code=%v", uid, pillID, ack.Code)
		ctx.CastPlayerMsg(uid, ack)
		return
	}
	ack.Data = cultivation.BuildData(p)
	ctx.CastPlayerMsg(uid, ack)
	ctl_assets.PushChanges(ctx)
	tlog.Log.Info("[ctl_cultivation/OnUsePill] 服丹成功, pid=%v pill=%v progress=%v", uid, pillID, ack.GetData().GetProgress())
}

// OnBreakthrough 结算修为后校验并突破到下一境界，成功时返回修炼数据并在跨大境界时同步天梯赛区迁移。
func OnBreakthrough(ctx *core.Context, req *pb.CultivationBreakthroughReq) {
	uid := ctx.PlayerID()
	p := ctx.GetPlayer()
	now := comm.Now()
	var beforeRealm int32
	if m := p.GetCultivationMgr(); m != nil {
		beforeRealm = m.GetRealmID()
	}
	ack := &pb.CultivationBreakthroughAck{RequestId: req.GetRequestId()}
	if ack.Code = cultivation.Breakthrough(p, now); ack.Code != pb_common.ErrCode_OK {
		tlog.Log.Error("[ctl_cultivation/OnBreakthrough] 突破校验失败, pid=%v code=%v", uid, ack.Code)
		ctx.CastPlayerMsg(uid, ack)
		return
	}
	ack.Data = cultivation.BuildData(p)
	ctx.CastPlayerMsg(uid, ack)
	afterRealm := ack.GetData().GetRealmId()
	if ladder.ShouldSyncBreakthrough(beforeRealm, afterRealm) {
		if call, code := ladder.BuildSyncRealmCall(p); code == pb_common.ErrCode_OK {
			ctx.CastCall(def.CrossClient, call, func(_ tree.Context, _ interface{}, err error) {
				if err != nil {
					tlog.Log.Warn("[ctl_cultivation/OnBreakthrough] 同步天梯大境界迁移失败, pid=%v realm=%v err=%v", uid, afterRealm, err)
				}
			})
		}
	}
	tlog.Log.Info("[ctl_cultivation/OnBreakthrough] 突破成功, pid=%v realm=%v", uid, afterRealm)
}
