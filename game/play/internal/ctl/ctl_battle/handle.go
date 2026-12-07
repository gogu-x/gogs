package ctl_battle

import (
	"context"
	"errors"

	battleengine "github.com/gogu-x/gogs/battle/battle"
	"github.com/gogu-x/gogs/def"
	"github.com/gogu-x/gogs/game/battle"
	"github.com/gogu-x/gogs/game/play/internal/core"
	"github.com/gogu-x/gogs/game/play/internal/player/combat"
	"github.com/gogu-x/gogs/game/play/internal/player/task"
	"github.com/gogu-x/gogs/ipb"
	"github.com/gogu-x/gogs/pb/cspb/pb_battle"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
	"github.com/gogu-x/tree"
	"github.com/gogu-x/tree/comm"
	"github.com/gogu-x/tree/tlog"
)

// Register 注册战斗模块的全部客户端消息和战斗结算消息。
func Register(actor *core.PlayerActor) {
	core.RegisterPlayerMsg(actor, (*pb_battle.StartBattleReq)(nil), OnCreateBattle)
	core.RegisterPlayerMsg(actor, (*pb_battle.BattleInputReq)(nil), OnBattleInput)
	core.RegisterPlayerMsg(actor, (*pb_battle.ClaimBattleGrantReq)(nil), OnClaimBattleGrant)
	core.RegisterPlayerMsg(actor, (*pb_common.GetRoleCombatStatsReq)(nil), OnGetRoleCombatStats)
	core.RegisterSysMsg(actor, (*battle.Settlement)(nil), OnBattleFinished)
}

// RegisterEvent 注册任务模块监听的玩家业务事件，登录和战斗胜利由事件触发任务。
func RegisterEvent(actor *core.PlayerActor) {
	actor.OnEvent(core.BattleSettled, OnBattleSettled, 0)
}

// OnCreateBattle 用服务端玩家数据组装爬塔战斗请求并提交给战斗客户端，结果异步回给当前会话。
func OnCreateBattle(ctx *core.Context, req *pb_battle.StartBattleReq) {
	uid := ctx.PlayerID()
	request, code := combat.BuildTowerRequest(ctx.GetPlayer(), req)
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

// OnGetRoleCombatStats 用战斗配置编译器计算角色最终属性，成功时返回属性，失败时只返回错误码。
func OnGetRoleCombatStats(ctx *core.Context, req *pb_common.GetRoleCombatStatsReq) {
	uid := ctx.PlayerID()
	ack := &pb_common.GetRoleCombatStatsAck{RequestId: req.GetRequestId()}
	defer ctx.CastPlayerMsg(uid, ack)

	snapshot, code := combat.BuildRole(ctx.GetPlayer())
	if code != pb_common.ErrCode_OK {
		ack.Code = code
		tlog.Log.Error("[ctl_battle/OnGetRoleCombatStats] 组装角色快照失败, pid=%v code=%v", uid, code)
		return
	}
	attributes, err := battleengine.NewDefaultConfigCompiler().CalculateRoleAttributes(snapshot)
	if err != nil {
		ack.Code = pb_common.ErrCode_CONFIG_UNAVAILABLE
		tlog.Log.Error("[ctl_battle/OnGetRoleCombatStats] 计算战斗属性失败, pid=%v err=%v", uid, err)
		return
	}
	ack.Code = pb_common.ErrCode_OK
	ack.Data = &pb_common.RoleCombatStatsData{
		RoleId: snapshot.GetRoleId(), MaxHp: attributes.GetMaxHP(), Attack: attributes.GetAttack(),
		Defense: attributes.GetDefense(), Speed: attributes.GetSpeed(),
	}
}

// OnBattleFinished 校验结算包含当前玩家后触发战斗结算事件，由各玩法监听处理。
func OnBattleFinished(ctx *core.Context, settlement *battle.Settlement) {
	uid := ctx.PlayerID()
	if settlement == nil || settlement.BattleID == "" {
		tlog.Log.Error("[ctl_battle/OnBattleFinished] 结算数据不完整, pid=%v", uid)
		return
	}
	if !IsParticipant(settlement, uid) {
		tlog.Log.Error("[ctl_battle/OnBattleFinished] 结算中没有当前玩家, pid=%v battleID=%v", uid, settlement.BattleID)
		return
	}
	tlog.Log.Info("[ctl_battle/OnBattleFinished] 收到玩家战斗结算, pid=%v battleID=%v type=%v outcome=%v units=%v checksum=%v",
		uid, settlement.BattleID, settlement.BattleType, settlement.Outcome, len(settlement.Units), settlement.Checksum)
	arg := comm.NewArg()
	arg.Set("settlement", settlement)
	ctx.Emit(core.BattleSettled, arg)
}

// IsParticipant 判断战斗结算的参战玩家中是否包含指定玩家。
func IsParticipant(settlement *battle.Settlement, uid uint64) bool {
	for _, participant := range settlement.Participants {
		if participant.UID == uid {
			return true
		}
	}
	return false
}

// OnBattleSettled 当前玩家作为进攻方获胜时触发战斗胜利任务，参数为战斗类型；测试战斗不计入。
func OnBattleSettled(actor *core.PlayerActor, arg *comm.Arg) {
	value, _ := arg.Get("settlement")
	settlement, ok := value.(*battle.Settlement)
	if !ok || settlement == nil {
		tlog.Log.Error("[ctl_task/OnBattleSettled] 结算事件缺少结算数据, pid=%v", actor.UID)
		return
	}
	battleType := settlement.BattleType
	if settlement.Outcome != pb_battle.BattleOutcome_BATTLE_OUTCOME_ATTACKER_WIN ||
		battleType == pb_battle.BattleType_BATTLE_TYPE_UNSPECIFIED ||
		battleType == pb_battle.BattleType_BATTLE_TYPE_TEST {
		return
	}
	p := actor.GetPlayer()
	if !IsParticipant(settlement, p.GetUID()) {
		return
	}
	task.Publish(p, task.Event{Goal: def.TaskBattleWin, Count: 1, Param: int64(battleType)})
}
