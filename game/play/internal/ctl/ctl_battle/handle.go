package ctl_battle

import (
	"context"
	"errors"

	"github.com/gogu-x/gogs/def"
	"github.com/gogu-x/gogs/game/battle"
	"github.com/gogu-x/gogs/game/play/internal/core"
	"github.com/gogu-x/gogs/game/play/internal/ctl/ctl_assets"
	"github.com/gogu-x/gogs/game/play/internal/logic/combat"
	"github.com/gogu-x/gogs/game/play/internal/logic/ladder"
	"github.com/gogu-x/gogs/game/play/internal/logic/multirealm"
	"github.com/gogu-x/gogs/game/play/internal/logic/realm"
	"github.com/gogu-x/gogs/game/play/internal/logic/room"
	"github.com/gogu-x/gogs/ipb"
	"github.com/gogu-x/gogs/pb/cspb/pb_battle"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
	"github.com/gogu-x/gogs/pb/cspb/pb_multirealm"
	"github.com/gogu-x/gogs/pb/sspb"
	"github.com/gogu-x/tree"
	"github.com/gogu-x/tree/comm"
	"github.com/gogu-x/tree/tlog"
)

// Register 注册战斗模块的全部客户端消息和战斗结算消息。
func Register(actor *core.PlayerActor) {
	core.RegisterPlayerMsg(actor, (*pb_battle.StartBattleReq)(nil), OnCreateBattle)
	core.RegisterPlayerMsg(actor, (*pb_battle.BattleInputReq)(nil), OnBattleInput)
	core.RegisterPlayerMsg(actor, (*pb_battle.ClaimBattleGrantReq)(nil), OnClaimBattleGrant)
	core.RegisterPlayerMsg(actor, (*pb_battle.SurrenderBattleReq)(nil), OnSurrenderBattle)
	core.RegisterPlayerMsg(actor, (*pb_common.GetRoleCombatStatsReq)(nil), OnGetRoleCombatStats)
	core.RegisterSysMsg(actor, (*battle.Settlement)(nil), OnBattleFinished)
}

// RegisterEvent 注册任务模块监听的玩家业务事件，登录和战斗胜利由事件触发任务。
func RegisterEvent(actor *core.PlayerActor) {
	actor.OnEvent(core.BattleSettled, OnBattleSettled, 0)
}

// OnCreateBattle 按玩法组装权威战斗请求并提交给战斗客户端，结果异步回给当前会话。
func OnCreateBattle(ctx *core.Context, req *pb_battle.StartBattleReq) {
	if req.GetBattleType() == pb_battle.BattleType_BATTLE_TYPE_MULTI_REALM || req.GetRoomId() != "" {
		onCreateMultiRealmBattle(ctx, req)
		return
	}
	if req.GetBattleType() == pb_battle.BattleType_BATTLE_TYPE_PVP {
		onResyncPVPBattle(ctx, req)
		return
	}
	uid := ctx.PlayerID()
	build := combat.BuildTowerRequest
	if req.GetBattleType() == pb_battle.BattleType_BATTLE_TYPE_REALM || req.GetRealmId() != "" || req.GetRealmPointId() != 0 {
		build = realm.BuildRequest
	}
	request, code := build(ctx.GetPlayer(), req)
	if code != pb_common.ErrCode_OK {
		tlog.Log.Error("[ctl_battle/OnCreateBattle] 组装战斗请求失败, pid=%v code=%v", uid, code)
		ctx.CastPlayerMsg(uid, &pb_battle.StartBattleAck{Code: code})
		return
	}
	reply := ipb.SessionReply(uid, ctx.SessionGeneration())
	ok := ctx.CastCall(def.BattleClient, &battle.Begin{Request: request}, func(_ tree.Context, value interface{}, err error) {
		ack := StartAck(value, err)
		if ack.GetCode() != pb_common.ErrCode_OK {
			tlog.Log.Error("[ctl_battle/OnCreateBattle] 创建战斗失败, pid=%v code=%v err=%v", uid, ack.GetCode(), err)
		}
		if !reply(ack) {
			tlog.Log.Error("[ctl_battle/OnCreateBattle] 战斗响应投递失败, pid=%v", uid)
		}
	})
	if !ok {
		tlog.Log.Error("[ctl_battle/OnCreateBattle] 战斗客户端不可用, pid=%v", uid)
		ctx.CastPlayerMsg(uid, &pb_battle.StartBattleAck{Code: pb_common.ErrCode_BATTLE_UNAVAILABLE})
	}
}

// onResyncPVPBattle 处理天梯 PVP 的两种入场请求：
// 1) 未带 join_battle_id 但带 business_id(match_id)：客户端战斗加载页已完成，向 Cross 上报就绪，待全员就绪后由 Cross 统一创建战斗并下发快照；
// 2) 带 join_battle_id：断线重连或战斗已创建后主动拉取最新战斗快照。
func onResyncPVPBattle(ctx *core.Context, req *pb_battle.StartBattleReq) {
	uid := ctx.PlayerID()
	if req == nil {
		ctx.CastPlayerMsg(uid, &pb_battle.StartBattleAck{Code: pb_common.ErrCode_INVALID_BATTLE_REQUEST})
		return
	}
	if req.GetJoinBattleId() == "" && req.GetBusinessId() != "" {
		readyCall, code := ladder.BuildBattleReadyCall(uid, req.GetBusinessId())
		if code != pb_common.ErrCode_OK {
			ctx.CastPlayerMsg(uid, &pb_battle.StartBattleAck{Code: code})
			return
		}
		actor := ctx.Actor
		reply := ipb.SessionReply(uid, ctx.SessionGeneration())
		if !ctx.CastCall(def.CrossClient, readyCall, func(cbTree tree.Context, value interface{}, err error) {
			if err != nil {
				_ = reply(&pb_battle.StartBattleAck{Code: room.MapCallError(err)})
				return
			}
			ack, ok := value.(*sspb.CrossLadderBattleReadyAck)
			if !ok || ack == nil {
				_ = reply(&pb_battle.StartBattleAck{Code: pb_common.ErrCode_CROSS_UNAVAILABLE})
				return
			}
			if ack.GetCode() != pb_common.ErrCode_OK {
				_ = reply(&pb_battle.StartBattleAck{Code: ack.GetCode()})
				return
			}
			// 若战斗已创建完成（如重连补报或兜底建战刚触发），顺带向 BattleClient 拉取最新快照。
			if ack.GetBattleId() != "" {
				cbCtx := &core.Context{Actor: actor, TreeCtx: cbTree}
				syncReq := &pb_battle.StartBattleReq{
					UID:          uid,
					BattleType:   pb_battle.BattleType_BATTLE_TYPE_PVP,
					JoinBattleId: ack.GetBattleId(),
				}
				if !cbCtx.CastCall(def.BattleClient, &battle.Begin{Request: syncReq}, func(_ tree.Context, bVal interface{}, bErr error) {
					_ = reply(StartAck(bVal, bErr))
				}) {
					_ = reply(&pb_battle.StartBattleAck{Code: pb_common.ErrCode_BATTLE_UNAVAILABLE})
				}
				return
			}
			_ = reply(&pb_battle.StartBattleAck{Code: pb_common.ErrCode_OK})
		}) {
			ctx.CastPlayerMsg(uid, &pb_battle.StartBattleAck{Code: pb_common.ErrCode_CROSS_UNAVAILABLE})
		}
		return
	}
	if req.GetJoinBattleId() == "" {
		ctx.CastPlayerMsg(uid, &pb_battle.StartBattleAck{Code: pb_common.ErrCode_INVALID_BATTLE_REQUEST})
		return
	}
	syncReq := &pb_battle.StartBattleReq{
		UID:          uid,
		BattleType:   pb_battle.BattleType_BATTLE_TYPE_PVP,
		JoinBattleId: req.GetJoinBattleId(),
	}
	reply := ipb.SessionReply(uid, ctx.SessionGeneration())
	if !ctx.CastCall(def.BattleClient, &battle.Begin{Request: syncReq}, func(_ tree.Context, value interface{}, err error) {
		_ = reply(StartAck(value, err))
	}) {
		ctx.CastPlayerMsg(uid, &pb_battle.StartBattleAck{Code: pb_common.ErrCode_BATTLE_UNAVAILABLE})
	}
}

// onCreateMultiRealmBattle 先经跨服秘境房间仲裁点位开战或助战，再向 BattleClient 发起开放战斗创建或加入。
func onCreateMultiRealmBattle(ctx *core.Context, req *pb_battle.StartBattleReq) {
	uid := ctx.PlayerID()
	engageCall, code := multirealm.BuildEngagePointCall(ctx.GetPlayer(), req)
	if code != pb_common.ErrCode_OK {
		tlog.Log.Error("[ctl_battle/onCreateMultiRealmBattle] 校验多人秘境开战请求失败, pid=%v code=%v", uid, code)
		ctx.CastPlayerMsg(uid, &pb_battle.StartBattleAck{Code: code})
		return
	}
	actor := ctx.Actor
	roomID := req.GetRoomId()
	reply := ipb.SessionReply(uid, ctx.SessionGeneration())
	if !ctx.CastCall(def.CrossClient, engageCall, func(cbTree tree.Context, value interface{}, err error) {
		if err != nil {
			reply(&pb_battle.StartBattleAck{Code: room.MapCallError(err)})
			return
		}
		engageAck, ok := value.(*sspb.CrossEngageMultiRealmPointAck)
		if !ok || engageAck == nil {
			reply(&pb_battle.StartBattleAck{Code: pb_common.ErrCode_CROSS_UNAVAILABLE})
			return
		}
		if engageAck.GetCode() != pb_common.ErrCode_OK {
			reply(&pb_battle.StartBattleAck{Code: engageAck.GetCode()})
			return
		}
		cbCtx := &core.Context{Actor: actor, TreeCtx: cbTree}
		request, buildCode := multirealm.BuildBattleRequest(cbCtx.GetPlayer(), roomID, engageAck)
		if buildCode != pb_common.ErrCode_OK {
			abortMultiRealmEngage(cbCtx, uid, roomID, engageAck.GetPointId(), engageAck.GetActiveBattleId())
			reply(&pb_battle.StartBattleAck{Code: buildCode})
			return
		}
		submitted := cbCtx.CastCall(def.BattleClient, &battle.Begin{Request: request}, func(battleTree tree.Context, bVal interface{}, bErr error) {
			ack := StartAck(bVal, bErr)
			if ack.GetCode() != pb_common.ErrCode_OK {
				tlog.Log.Error("[ctl_battle/onCreateMultiRealmBattle] 提交战斗失败, pid=%v room=%v point=%v code=%v err=%v",
					uid, roomID, engageAck.GetPointId(), ack.GetCode(), bErr)
				abortMultiRealmEngage(&core.Context{Actor: actor, TreeCtx: battleTree}, uid, roomID, engageAck.GetPointId(), engageAck.GetActiveBattleId())
			}
			_ = reply(ack)
		})
		if !submitted {
			abortMultiRealmEngage(cbCtx, uid, roomID, engageAck.GetPointId(), engageAck.GetActiveBattleId())
			reply(&pb_battle.StartBattleAck{Code: pb_common.ErrCode_BATTLE_UNAVAILABLE})
		}
	}) {
		ctx.CastPlayerMsg(uid, &pb_battle.StartBattleAck{Code: pb_common.ErrCode_CROSS_UNAVAILABLE})
	}
}

// abortMultiRealmEngage 在本地开战提交失败时异步通知跨服房间回滚点位占用。
func abortMultiRealmEngage(ctx *core.Context, uid uint64, roomID string, pointID int32, battleID string) {
	if ctx == nil || uid == 0 || roomID == "" || pointID <= 0 {
		return
	}
	abortCall := multirealm.BuildAbortPointCall(uid, roomID, pointID, battleID)
	ctx.CastCall(def.CrossClient, abortCall, func(tree.Context, interface{}, error) {})
}

// StartAck 把战斗客户端的创建结果转换为客户端回包，失败时只返回错误码。
func StartAck(value interface{}, err error) *pb_battle.StartBattleAck {
	state, valid := value.(battle.State)
	switch {
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, tree.ErrTimeout):
		return &pb_battle.StartBattleAck{Code: pb_common.ErrCode_BATTLE_TIMEOUT}
	case errors.Is(err, battle.ErrUnavailable):
		return &pb_battle.StartBattleAck{Code: pb_common.ErrCode_BATTLE_UNAVAILABLE}
	case errors.Is(err, battle.ErrInvalidRequest):
		return &pb_battle.StartBattleAck{Code: pb_common.ErrCode_INVALID_BATTLE_REQUEST}
	case errors.Is(err, battle.ErrInProgress):
		return &pb_battle.StartBattleAck{Code: pb_common.ErrCode_BATTLE_IN_PROGRESS}
	case err != nil, !valid:
		return &pb_battle.StartBattleAck{Code: pb_common.ErrCode_BATTLE_CREATE_FAILED}
	}
	return &pb_battle.StartBattleAck{Code: pb_common.ErrCode_OK, BattleId: state.BattleID}
}

// OnBattleInput 以当前登录玩家身份转交战斗输入，战斗客户端不可用时只返回错误码。
func OnBattleInput(ctx *core.Context, req *pb_battle.BattleInputReq) {
	uid := ctx.PlayerID()
	req.UID = uid
	if !ctx.Cast(def.BattleClient, req) {
		tlog.Log.Error("[ctl_battle/OnBattleInput] 战斗客户端不可用, pid=%v battle=%v", uid, req.GetBattleId())
		ctx.CastPlayerMsg(uid, &pb_battle.BattleInputAck{Code: pb_common.ErrCode_BATTLE_UNAVAILABLE, BattleId: req.GetBattleId(), UnitId: req.GetUnitId(), Sequence: req.GetSequence()})
	}
}

// OnClaimBattleGrant 以当前登录玩家身份转交领取请求，客户端只能指定服务端发放编号。
func OnClaimBattleGrant(ctx *core.Context, req *pb_battle.ClaimBattleGrantReq) {
	uid := ctx.PlayerID()
	req.UID = uid
	if !ctx.Cast(def.BattleClient, req) {
		tlog.Log.Error("[ctl_battle/OnClaimBattleGrant] 战斗客户端不可用, pid=%v battle=%v", uid, req.GetBattleId())
		ctx.CastPlayerMsg(uid, &pb_battle.ClaimBattleGrantAck{Code: pb_common.ErrCode_BATTLE_UNAVAILABLE, BattleId: req.GetBattleId(), UnitId: req.GetUnitId(), GrantId: req.GetGrantId()})
	}
}

// OnSurrenderBattle 以当前登录玩家身份转交主动认输请求至战斗客户端。
func OnSurrenderBattle(ctx *core.Context, req *pb_battle.SurrenderBattleReq) {
	uid := ctx.PlayerID()
	req.UID = uid
	if !ctx.Cast(def.BattleClient, req) {
		tlog.Log.Error("[ctl_battle/OnSurrenderBattle] 战斗客户端不可用, pid=%v battle=%v", uid, req.GetBattleId())
		ctx.CastPlayerMsg(uid, &pb_battle.SurrenderBattleAck{Code: pb_common.ErrCode_BATTLE_UNAVAILABLE, BattleId: req.GetBattleId()})
	}
}

// OnGetRoleCombatStats 用战斗配置编译器计算角色最终属性，成功时返回属性，失败时只返回错误码。
func OnGetRoleCombatStats(ctx *core.Context, req *pb_common.GetRoleCombatStatsReq) {
	uid := ctx.PlayerID()
	ack := &pb_common.GetRoleCombatStatsAck{RequestId: req.GetRequestId()}
	ack.Data, ack.Code = combat.RoleStats(ctx.GetPlayer())
	ctx.CastPlayerMsg(uid, ack)
}

// OnBattleFinished 校验结算包含当前玩家后触发战斗结算事件，由各玩法监听处理。
func OnBattleFinished(ctx *core.Context, settlement *battle.Settlement) {
	uid := ctx.PlayerID()
	if settlement == nil || settlement.BattleID == "" {
		tlog.Log.Error("[ctl_battle/OnBattleFinished] 结算数据不完整, pid=%v", uid)
		return
	}
	if !settlement.IsParticipant(uid) {
		tlog.Log.Error("[ctl_battle/OnBattleFinished] 结算中没有当前玩家, pid=%v battleID=%v", uid, settlement.BattleID)
		return
	}
	tlog.Log.Info("[ctl_battle/OnBattleFinished] 收到玩家战斗结算, pid=%v battleID=%v type=%v outcome=%v units=%v checksum=%v",
		uid, settlement.BattleID, settlement.BattleType, settlement.Outcome, len(settlement.Units), settlement.Checksum)
	if settlement.BattleType == pb_battle.BattleType_BATTLE_TYPE_MULTI_REALM {
		onMultiRealmBattleFinished(ctx, settlement)
		return
	}
	if settlement.BattleType == pb_battle.BattleType_BATTLE_TYPE_PVP && settlement.LadderMatchID != "" {
		onLadderBattleFinished(ctx, settlement)
		return
	}
	if settlement.BattleType == pb_battle.BattleType_BATTLE_TYPE_REALM && settlement.Outcome == pb_battle.BattleOutcome_BATTLE_OUTCOME_ATTACKER_WIN {
		ack := realm.Settle(ctx.GetPlayer(), settlement)
		if ack == nil {
			// 重复或无效的秘境胜利也不能触发胜利任务。
			return
		}
		if ack.Code != pb_common.ErrCode_OK {
			tlog.Log.Error("[ctl_battle/OnBattleFinished] 秘境胜利发奖失败, pid=%v battleID=%v realm=%v point=%v code=%v",
				uid, settlement.BattleID, settlement.RealmID, settlement.RealmPointID, ack.Code)
			ctx.CastPlayerMsg(uid, ack)
			return
		}
		ctl_assets.PushChanges(ctx)
		ctx.CastPlayerMsg(uid, ack)
	}
	arg := comm.NewArg()
	arg.Set("settlement", settlement)
	ctx.Emit(core.BattleSettled, arg)
}

// onMultiRealmBattleFinished 将多人秘境终局同步至跨服房间（胜利推进揭雾并发奖，失败或平局释放点位锁）。
func onMultiRealmBattleFinished(ctx *core.Context, settlement *battle.Settlement) {
	uid := ctx.PlayerID()
	call, code := multirealm.BuildSettleBattleCall(uid, settlement)
	if code != pb_common.ErrCode_OK {
		ctx.CastPlayerMsg(uid, &pb_multirealm.MultiRealmBattleSettledNtf{
			Code:     code,
			RoomId:   settlement.RoomID,
			RealmId:  settlement.RealmID,
			PointId:  settlement.RealmPointID,
			BattleId: settlement.BattleID,
		})
		return
	}
	actor := ctx.Actor
	if !ctx.CastCall(def.CrossClient, call, func(cbTree tree.Context, value interface{}, err error) {
		cbCtx := &core.Context{Actor: actor, TreeCtx: cbTree}
		if err != nil {
			cbCtx.CastPlayerMsg(uid, &pb_multirealm.MultiRealmBattleSettledNtf{
				Code:     room.MapCallError(err),
				RoomId:   settlement.RoomID,
				RealmId:  settlement.RealmID,
				PointId:  settlement.RealmPointID,
				BattleId: settlement.BattleID,
			})
			return
		}
		ack, _ := value.(*sspb.CrossSettleMultiRealmBattleAck)
		ntf, granted := multirealm.ApplyBattleSettlement(cbCtx.GetPlayer(), settlement, ack)
		if granted {
			ctl_assets.PushChanges(cbCtx)
		}
		cbCtx.CastPlayerMsg(uid, ntf)
		if ntf.GetCode() == pb_common.ErrCode_OK && settlement.Outcome == pb_battle.BattleOutcome_BATTLE_OUTCOME_ATTACKER_WIN {
			arg := comm.NewArg()
			arg.Set("settlement", settlement)
			cbCtx.Emit(core.BattleSettled, arg)
		}
	}) {
		ctx.CastPlayerMsg(uid, &pb_multirealm.MultiRealmBattleSettledNtf{
			Code:     pb_common.ErrCode_CROSS_UNAVAILABLE,
			RoomId:   settlement.RoomID,
			RealmId:  settlement.RealmID,
			PointId:  settlement.RealmPointID,
			BattleId: settlement.BattleID,
		})
	}
}

// onLadderBattleFinished 将天梯 PVP 终局结果异步回报跨服主节点完成强幂等积分与榜单结算。
func onLadderBattleFinished(ctx *core.Context, settlement *battle.Settlement) {
	uid := ctx.PlayerID()
	call, code := ladder.BuildSettleBattleCall(uid, settlement)
	if code != pb_common.ErrCode_OK {
		return
	}
	ctx.CastCall(def.CrossClient, call, func(_ tree.Context, _ interface{}, err error) {
		if err != nil {
			tlog.Log.Warn("[ctl_battle/onLadderBattleFinished] 上报天梯结算失败, pid=%v match=%v battle=%v err=%v",
				uid, settlement.LadderMatchID, settlement.BattleID, err)
		}
	})
}

// OnBattleSettled 当前玩家作为进攻方获胜时触发战斗胜利任务，参数为战斗类型；测试战斗不计入。
func OnBattleSettled(actor *core.PlayerActor, arg *comm.Arg) {
	value, _ := arg.Get("settlement")
	settlement, ok := value.(*battle.Settlement)
	if !ok || settlement == nil {
		tlog.Log.Error("[ctl_battle/OnBattleSettled] 结算事件缺少结算数据, pid=%v", actor.UID)
		return
	}
	combat.PublishBattleWin(actor.GetPlayer(), settlement)
}
