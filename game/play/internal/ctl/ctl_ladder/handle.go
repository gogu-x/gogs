package ctl_ladder

import (
	"github.com/gogu-x/gogs/def"
	"github.com/gogu-x/gogs/game/battle"
	"github.com/gogu-x/gogs/game/play/internal/core"
	"github.com/gogu-x/gogs/game/play/internal/ctl/ctl_assets"
	"github.com/gogu-x/gogs/game/play/internal/logic/ladder"
	"github.com/gogu-x/gogs/game/play/internal/logic/room"
	"github.com/gogu-x/gogs/ipb"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
	"github.com/gogu-x/gogs/pb/cspb/pb_ladder"
	"github.com/gogu-x/gogs/pb/sspb"
	"github.com/gogu-x/tree"
	"github.com/gogu-x/tree/comm"
)

// Register 注册天梯赛全部客户端消息入口。
func Register(actor *core.PlayerActor) {
	core.RegisterPlayerMsg(actor, (*pb_ladder.GetLadderInfoReq)(nil), OnGetInfo)
	core.RegisterPlayerMsg(actor, (*pb_ladder.GetLadderRankReq)(nil), OnGetRank)
	core.RegisterPlayerMsg(actor, (*pb_ladder.GetLadderHistoryReq)(nil), OnGetHistory)
	core.RegisterPlayerMsg(actor, (*pb_ladder.ClaimLadderTierRewardReq)(nil), OnClaimTierReward)
	core.RegisterPlayerMsg(actor, (*pb_ladder.StartLadderMatchReq)(nil), OnStartMatch)
	core.RegisterPlayerMsg(actor, (*pb_ladder.CancelLadderMatchReq)(nil), OnCancelMatch)
}

// RegisterEvent 注册玩家登出/重连事件，用于自动退出匹配队列以及通知 PVP 战斗断线重连状态。
func RegisterEvent(actor *core.PlayerActor) {
	actor.OnEvent(core.PlayerOnLogout, OnLogout, 0)
	actor.OnEvent(core.PlayerOnLogin, OnLogin, 0)
}

// OnGetInfo 代理转发天梯主界面档案与活跃对局恢复查询请求至跨服天梯主节点。
func OnGetInfo(ctx *core.Context, req *pb_ladder.GetLadderInfoReq) {
	uid := ctx.PlayerID()
	call, code := ladder.BuildGetInfoCall(ctx.GetPlayer(), req)
	if code != pb_common.ErrCode_OK {
		ctx.CastPlayerMsg(uid, &pb_ladder.GetLadderInfoAck{Code: code})
		return
	}
	reply := ipb.SessionReply(uid, ctx.SessionGeneration())
	if !ctx.CastCall(def.CrossClient, call, func(_ tree.Context, value interface{}, err error) {
		if err != nil {
			reply(&pb_ladder.GetLadderInfoAck{Code: room.MapCallError(err)})
			return
		}
		ack, ok := value.(*sspb.CrossGetLadderInfoAck)
		if !ok || ack == nil {
			reply(&pb_ladder.GetLadderInfoAck{Code: pb_common.ErrCode_CROSS_UNAVAILABLE})
			return
		}
		reply(&pb_ladder.GetLadderInfoAck{Code: ack.GetCode(), Summary: ack.GetSummary()})
	}) {
		ctx.CastPlayerMsg(uid, &pb_ladder.GetLadderInfoAck{Code: pb_common.ErrCode_CROSS_UNAVAILABLE})
	}
}

// OnGetRank 代理转发指定大境界赛区的天梯排行榜查询请求至跨服天梯主节点。
func OnGetRank(ctx *core.Context, req *pb_ladder.GetLadderRankReq) {
	uid := ctx.PlayerID()
	call, code := ladder.BuildGetRankCall(uid, req)
	if code != pb_common.ErrCode_OK {
		ctx.CastPlayerMsg(uid, &pb_ladder.GetLadderRankAck{Code: code})
		return
	}
	reply := ipb.SessionReply(uid, ctx.SessionGeneration())
	if !ctx.CastCall(def.CrossClient, call, func(_ tree.Context, value interface{}, err error) {
		if err != nil {
			reply(&pb_ladder.GetLadderRankAck{Code: room.MapCallError(err)})
			return
		}
		ack, ok := value.(*sspb.CrossGetLadderRankAck)
		if !ok || ack == nil {
			reply(&pb_ladder.GetLadderRankAck{Code: pb_common.ErrCode_CROSS_UNAVAILABLE})
			return
		}
		reply(&pb_ladder.GetLadderRankAck{
			Code:      ack.GetCode(),
			Mode:      ack.GetMode(),
			BracketId: ack.GetBracketId(),
			Entries:   ack.GetEntries(),
			SelfEntry: ack.GetSelfEntry(),
		})
	}) {
		ctx.CastPlayerMsg(uid, &pb_ladder.GetLadderRankAck{Code: pb_common.ErrCode_CROSS_UNAVAILABLE})
	}
}

// OnGetHistory 代理转发玩家近期交锋录查询请求至跨服天梯主节点。
func OnGetHistory(ctx *core.Context, req *pb_ladder.GetLadderHistoryReq) {
	uid := ctx.PlayerID()
	call, code := ladder.BuildGetHistoryCall(uid, req)
	if code != pb_common.ErrCode_OK {
		ctx.CastPlayerMsg(uid, &pb_ladder.GetLadderHistoryAck{Code: code})
		return
	}
	reply := ipb.SessionReply(uid, ctx.SessionGeneration())
	if !ctx.CastCall(def.CrossClient, call, func(_ tree.Context, value interface{}, err error) {
		if err != nil {
			reply(&pb_ladder.GetLadderHistoryAck{Code: room.MapCallError(err)})
			return
		}
		ack, ok := value.(*sspb.CrossGetLadderHistoryAck)
		if !ok || ack == nil {
			reply(&pb_ladder.GetLadderHistoryAck{Code: pb_common.ErrCode_CROSS_UNAVAILABLE})
			return
		}
		reply(&pb_ladder.GetLadderHistoryAck{
			Code:    ack.GetCode(),
			Mode:    ack.GetMode(),
			Records: ack.GetRecords(),
		})
	}) {
		ctx.CastPlayerMsg(uid, &pb_ladder.GetLadderHistoryAck{Code: pb_common.ErrCode_CROSS_UNAVAILABLE})
	}
}

// OnClaimTierReward 先经跨服主节点校验并标记段位首达资格，通过后在本服发奖入包并推送资产变化。
func OnClaimTierReward(ctx *core.Context, req *pb_ladder.ClaimLadderTierRewardReq) {
	uid := ctx.PlayerID()
	call, code := ladder.BuildClaimTierCall(uid, req)
	if code != pb_common.ErrCode_OK {
		ctx.CastPlayerMsg(uid, &pb_ladder.ClaimLadderTierRewardAck{
			Code:   code,
			Mode:   req.GetMode(),
			TierId: req.GetTierId(),
		})
		return
	}
	actor := ctx.Actor
	tierID := req.GetTierId()
	reply := ipb.SessionReply(uid, ctx.SessionGeneration())
	if !ctx.CastCall(def.CrossClient, call, func(cbTree tree.Context, value interface{}, err error) {
		if err != nil {
			reply(&pb_ladder.ClaimLadderTierRewardAck{Code: room.MapCallError(err), TierId: tierID})
			return
		}
		ack, ok := value.(*sspb.CrossClaimLadderTierAck)
		if !ok || ack == nil {
			reply(&pb_ladder.ClaimLadderTierRewardAck{Code: pb_common.ErrCode_CROSS_UNAVAILABLE, TierId: tierID})
			return
		}
		resCode := ack.GetCode()
		if resCode == pb_common.ErrCode_OK && actor != nil {
			cbCtx := &core.Context{Actor: actor, TreeCtx: cbTree}
			resCode = ladder.GrantTierRewards(cbCtx.GetPlayer(), tierID)
			if resCode == pb_common.ErrCode_OK {
				ctl_assets.PushChanges(cbCtx)
			}
		}
		reply(&pb_ladder.ClaimLadderTierRewardAck{
			Code:           resCode,
			Mode:           ack.GetMode(),
			TierId:         tierID,
			ClaimedTierIds: ack.GetClaimedTierIds(),
		})
	}) {
		ctx.CastPlayerMsg(uid, &pb_ladder.ClaimLadderTierRewardAck{Code: pb_common.ErrCode_CROSS_UNAVAILABLE, TierId: tierID})
	}
}

// OnStartMatch 校验玩家当前非战斗状态与解锁境界后，组装权威角色快照投递天梯匹配队列。
func OnStartMatch(ctx *core.Context, req *pb_ladder.StartLadderMatchReq) {
	uid := ctx.PlayerID()
	call, code := ladder.BuildStartMatchCall(ctx.GetPlayer(), req)
	if code != pb_common.ErrCode_OK {
		ctx.CastPlayerMsg(uid, &pb_ladder.StartLadderMatchAck{Code: code, Mode: req.GetMode()})
		return
	}
	actor := ctx.Actor
	reply := ipb.SessionReply(uid, ctx.SessionGeneration())
	// 先确认本服玩家当前不在进行中的战斗内，避免在战斗中重复排位。
	if !ctx.CastCall(def.BattleClient, &battle.GetState{UID: uid}, func(cbTree tree.Context, stateVal interface{}, stateErr error) {
		if stateErr == nil {
			if st, ok := stateVal.(battle.State); ok &&
				(st.Status == battle.Creating || st.Status == battle.CreateUnknown || st.Status == battle.Running) {
				reply(&pb_ladder.StartLadderMatchAck{Code: pb_common.ErrCode_BATTLE_IN_PROGRESS, Mode: req.GetMode()})
				return
			}
		}
		cbCtx := &core.Context{Actor: actor, TreeCtx: cbTree}
		if !cbCtx.CastCall(def.CrossClient, call, func(_ tree.Context, value interface{}, err error) {
			if err != nil {
				reply(&pb_ladder.StartLadderMatchAck{Code: room.MapCallError(err), Mode: req.GetMode()})
				return
			}
			ack, ok := value.(*sspb.CrossJoinLadderMatchAck)
			if !ok || ack == nil {
				reply(&pb_ladder.StartLadderMatchAck{Code: pb_common.ErrCode_CROSS_UNAVAILABLE, Mode: req.GetMode()})
				return
			}
			reply(&pb_ladder.StartLadderMatchAck{
				Code:              ack.GetCode(),
				Mode:              ack.GetMode(),
				SearchStartedUnix: ack.GetSearchStartedUnix(),
			})
		}) {
			reply(&pb_ladder.StartLadderMatchAck{Code: pb_common.ErrCode_CROSS_UNAVAILABLE, Mode: req.GetMode()})
		}
	}) {
		ctx.CastPlayerMsg(uid, &pb_ladder.StartLadderMatchAck{Code: pb_common.ErrCode_BATTLE_UNAVAILABLE, Mode: req.GetMode()})
	}
}

// OnCancelMatch 代理转发玩家主动取消天梯匹配请求至跨服主节点。
func OnCancelMatch(ctx *core.Context, req *pb_ladder.CancelLadderMatchReq) {
	uid := ctx.PlayerID()
	call, code := ladder.BuildCancelMatchCall(uid, req.GetMode(), pb_ladder.LadderCancelReason_LADDER_CANCEL_REASON_USER)
	if code != pb_common.ErrCode_OK {
		ctx.CastPlayerMsg(uid, &pb_ladder.CancelLadderMatchAck{Code: code, Mode: req.GetMode()})
		return
	}
	reply := ipb.SessionReply(uid, ctx.SessionGeneration())
	if !ctx.CastCall(def.CrossClient, call, func(_ tree.Context, value interface{}, err error) {
		if err != nil {
			reply(&pb_ladder.CancelLadderMatchAck{Code: room.MapCallError(err), Mode: req.GetMode()})
			return
		}
		ack, ok := value.(*sspb.CrossCancelLadderMatchAck)
		if !ok || ack == nil {
			reply(&pb_ladder.CancelLadderMatchAck{Code: pb_common.ErrCode_CROSS_UNAVAILABLE, Mode: req.GetMode()})
			return
		}
		reply(&pb_ladder.CancelLadderMatchAck{Code: ack.GetCode(), Mode: ack.GetMode()})
	}) {
		ctx.CastPlayerMsg(uid, &pb_ladder.CancelLadderMatchAck{Code: pb_common.ErrCode_CROSS_UNAVAILABLE, Mode: req.GetMode()})
	}
}

// OnLogout 玩家掉线/退出时自动取消排队，并通知可能正在进行的 PVP 战斗进入掉线重连倒计时。
func OnLogout(actor *core.PlayerActor, _ *comm.Arg) {
	if actor == nil || actor.UID == 0 {
		return
	}
	if battlePID, ok := tree.Lookup(def.BattleClient); ok {
		tree.Send(battlePID, &sspb.BattlePlayerConnectionNtf{Uid: actor.UID, Online: false})
	}
	call, code := ladder.BuildCancelMatchCall(actor.UID, pb_ladder.LadderMode_LADDER_MODE_1V1, pb_ladder.LadderCancelReason_LADDER_CANCEL_REASON_USER)
	if code != pb_common.ErrCode_OK {
		return
	}
	if crossPID, ok := tree.Lookup(def.CrossClient); ok {
		tree.Send(crossPID, call)
	}
}

// OnLogin 玩家上线/重连时通知 BattleClient 恢复进行中的 PVP 对局快照并解除断线托管。
func OnLogin(actor *core.PlayerActor, _ *comm.Arg) {
	if actor == nil || actor.UID == 0 {
		return
	}
	if battlePID, ok := tree.Lookup(def.BattleClient); ok {
		tree.Send(battlePID, &sspb.BattlePlayerConnectionNtf{Uid: actor.UID, Online: true})
	}
}
