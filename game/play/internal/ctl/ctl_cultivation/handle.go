package ctl_cultivation

import (
	"time"

	"github.com/gogu-x/gogs/def"

	"github.com/gogu-x/gogs/game/play/internal/core"
	"github.com/gogu-x/gogs/game/play/internal/ctl/ctl_assets"
	"github.com/gogu-x/gogs/game/play/internal/player/cultivation"
	"github.com/gogu-x/gogs/game/play/internal/player/task"
	"github.com/gogu-x/gogs/glconf"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_cultivation"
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
	if ack.Code = checkUsePill(p, pillID, now); ack.Code != pb_common.ErrCode_OK {
		tlog.Log.Error("[ctl_cultivation/OnUsePill] 服丹校验失败, pid=%v pill=%v code=%v", uid, pillID, ack.Code)
		ctx.CastPlayerMsg(uid, ack)
		return
	}
	cultivation.UsePill(p, pillID)
	task.Publish(p, task.Event{Goal: def.TaskUsePill, Count: 1, Param: int64(pillID)})
	ack.Data = cultivation.BuildData(p)
	ctx.CastPlayerMsg(uid, ack)
	ctl_assets.PushChanges(ctx)
	tlog.Log.Info("[ctl_cultivation/OnUsePill] 服丹成功, pid=%v pill=%v progress=%v", uid, pillID, ack.GetData().GetProgress())
}

// OnBreakthrough 结算修为后校验并突破到下一境界，成功时返回修炼数据，失败时只返回错误码。
func OnBreakthrough(ctx *core.Context, req *pb.CultivationBreakthroughReq) {
	uid := ctx.PlayerID()
	p := ctx.GetPlayer()
	now := comm.Now()
	ack := &pb.CultivationBreakthroughAck{RequestId: req.GetRequestId()}
	if ack.Code = checkBreakthrough(p, now); ack.Code != pb_common.ErrCode_OK {
		tlog.Log.Error("[ctl_cultivation/OnBreakthrough] 突破校验失败, pid=%v code=%v", uid, ack.Code)
		ctx.CastPlayerMsg(uid, ack)
		return
	}
	cultivation.Breakthrough(p)
	task.Publish(p, task.Event{Goal: def.TaskBreakthrough, Count: 1})
	ack.Data = cultivation.BuildData(p)
	ctx.CastPlayerMsg(uid, ack)
	tlog.Log.Info("[ctl_cultivation/OnBreakthrough] 突破成功, pid=%v realm=%v", uid, ack.GetData().GetRealmId())
}

// checkUsePill 校验丹药配置有效、当前境界可继续积累修为，且公共资源中有该丹药。
func checkUsePill(p cultivation.Player, pillID int32, now time.Time) pb_common.ErrCode {
	if code := cultivation.Settle(p, now); code != pb_common.ErrCode_OK {
		return code
	}
	if pill := glconf.GetCultivationPillCfgNoErr(pillID); pill == nil || pill.GetGain() <= 0 {
		return pb_common.ErrCode_CONFIG_UNAVAILABLE
	}
	m := p.GetCultivationMgr()
	realm := cultivation.CurrentRealm(m)
	if realm.GetNextID() == 0 || m.GetProgress() >= float64(realm.GetRequired()) {
		return pb_common.ErrCode_INVALID_ITEM_STATE
	}
	if p.GetAssetMgr().Get(uint64(pillID)) <= 0 {
		return pb_common.ErrCode_ITEM_NOT_OWNED
	}
	return pb_common.ErrCode_OK
}

// checkBreakthrough 校验当前境界有下一境界、修为已圆满且下一境界配置存在。
func checkBreakthrough(p cultivation.Player, now time.Time) pb_common.ErrCode {
	if code := cultivation.Settle(p, now); code != pb_common.ErrCode_OK {
		return code
	}
	m := p.GetCultivationMgr()
	realm := cultivation.CurrentRealm(m)
	next := realm.GetNextID()
	if next == 0 || m.GetProgress() < float64(realm.GetRequired()) {
		return pb_common.ErrCode_INVALID_ITEM_STATE
	}
	if glconf.GetCultivationRealmCfgNoErr(next) == nil {
		return pb_common.ErrCode_CONFIG_UNAVAILABLE
	}
	return pb_common.ErrCode_OK
}
