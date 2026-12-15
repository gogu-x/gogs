package ctl_task

import (
	"github.com/gogu-x/gogs/game/play/internal/core"
	"github.com/gogu-x/gogs/game/play/internal/ctl/ctl_assets"
	"github.com/gogu-x/gogs/game/play/internal/logic/task"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_task"
	"github.com/gogu-x/tree/comm"
	"github.com/gogu-x/tree/tlog"
)

// Register 注册任务模块的全部客户端消息。
func Register(actor *core.PlayerActor) {
	core.RegisterPlayerMsg(actor, (*pb.GetTaskListReq)(nil), OnGetTaskList)
	core.RegisterPlayerMsg(actor, (*pb.ClaimTaskReq)(nil), OnClaimTask)
}

// RegisterEvent 注册任务模块监听的玩家业务事件，登录和战斗胜利由事件触发任务。
func RegisterEvent(actor *core.PlayerActor) {
	actor.OnEvent(core.PlayerOnLogin, OnLogin, 0)
}

// OnGetTaskList 刷新任务周期后返回指定分类的任务状态，主线只返回当前任务。
func OnGetTaskList(ctx *core.Context, req *pb.GetTaskListReq) {
	uid := ctx.PlayerID()
	p := ctx.GetPlayer()
	category := int32(req.GetCategory())
	ack := &pb.GetTaskListAck{RequestId: req.GetRequestId()}
	if category < 0 || category > task.CategoryWeekly {
		ack.Code = pb_common.ErrCode_PARAM
		tlog.Log.Error("[ctl_task/OnGetTaskList] 任务分类无效, pid=%v category=%v", uid, category)
		ctx.CastPlayerMsg(uid, ack)
		return
	}
	task.Refresh(p)
	ack.Tasks = task.BuildList(p, category)
	ctx.CastPlayerMsg(uid, ack)
}

// OnClaimTask 校验任务可领取后发放通用奖励，成功时返回领取后的任务状态并推送资源变化，失败时只返回错误码。
func OnClaimTask(ctx *core.Context, req *pb.ClaimTaskReq) {
	uid := ctx.PlayerID()
	p := ctx.GetPlayer()
	taskID := req.GetTaskId()
	ack := &pb.ClaimTaskAck{RequestId: req.GetRequestId()}
	ack.Task, ack.Rewards, ack.Code = task.ClaimBuiltin(p, taskID)
	if ack.Code != pb_common.ErrCode_OK {
		tlog.Log.Error("[ctl_task/OnClaimTask] 领奖失败, pid=%v task=%v code=%v", uid, taskID, ack.Code)
		ctx.CastPlayerMsg(uid, ack)
		return
	}
	ctx.CastPlayerMsg(uid, ack)
	ctl_assets.PushChanges(ctx)
	tlog.Log.Info("[ctl_task/OnClaimTask] 领奖成功, pid=%v task=%v rewards=%v", uid, taskID, len(ack.GetRewards()))
}

// OnLogin 玩家登录后推进登录任务，同一自然日只计一次。
func OnLogin(actor *core.PlayerActor, _ *comm.Arg) {
	task.PublishLogin(actor.GetPlayer())
}
