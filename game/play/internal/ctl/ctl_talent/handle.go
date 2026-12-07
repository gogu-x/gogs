package ctl_talent

import (
	"github.com/gogu-x/gogs/def"
	"github.com/gogu-x/gogs/game/play/internal/core"
	"github.com/gogu-x/gogs/game/play/internal/player/talent"
	"github.com/gogu-x/gogs/game/play/internal/player/task"
	"github.com/gogu-x/gogs/glconf"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
	"github.com/gogu-x/gogs/pb/cspb/pb_talent"
	"github.com/gogu-x/tree/tlog"
)

// resetAllBranches 是协议约定的重置全部分支标记。
const resetAllBranches = -1

// Register 注册天赋模块的全部客户端消息。
func Register(actor *core.PlayerActor) {
	core.RegisterPlayerMsg(actor, (*pb_talent.GetRoleTalentReq)(nil), OnGetTalent)
	core.RegisterPlayerMsg(actor, (*pb_talent.LearnRoleTalentReq)(nil), OnLearnTalent)
	core.RegisterPlayerMsg(actor, (*pb_talent.ResetRoleTalentReq)(nil), OnResetTalent)
}

// OnGetTalent 返回玩家当前天赋数据，玩家没有天赋数据时 Data 为空。
func OnGetTalent(ctx *core.Context, req *pb_talent.GetRoleTalentReq) {
	uid := ctx.PlayerID()
	ack := &pb_talent.GetRoleTalentAck{RequestId: req.GetRequestId(), Code: pb_common.ErrCode_OK, Data: talent.BuildData(ctx.GetPlayer())}
	ctx.CastPlayerMsg(uid, ack)
}

// OnLearnTalent 校验并学习指定天赋节点，成功时返回最新天赋数据，失败时只返回错误码。
func OnLearnTalent(ctx *core.Context, req *pb_talent.LearnRoleTalentReq) {
	uid := ctx.PlayerID()
	p := ctx.GetPlayer()
	nodeID := req.GetNodeId()
	ack := &pb_talent.LearnRoleTalentAck{RequestId: req.GetRequestId()}

	if ack.Code = checkLearn(p.GetTalentMgr(), nodeID, talent.PlayerEarnedPoints(p)); ack.Code != pb_common.ErrCode_OK {
		tlog.Log.Error("[ctl_talent/OnLearnTalent] 学习校验失败, pid=%v node=%v code=%v", uid, nodeID, ack.Code)
		ctx.CastPlayerMsg(uid, ack)
		return
	}
	talent.Learn(p, nodeID)
	task.Publish(p, task.Event{Goal: def.TaskLearnTalent, Count: 1})
	ack.Data = talent.BuildData(p)
	ctx.CastPlayerMsg(uid, ack)
	tlog.Log.Info("[ctl_talent/OnLearnTalent] 天赋学习成功, pid=%v node=%v", uid, nodeID)
}

// OnResetTalent 校验并重置指定分支或全部分支的天赋，成功时返回最新天赋数据，失败时只返回错误码。
func OnResetTalent(ctx *core.Context, req *pb_talent.ResetRoleTalentReq) {
	uid := ctx.PlayerID()
	p := ctx.GetPlayer()
	branch := req.GetBranch()
	ack := &pb_talent.ResetRoleTalentAck{RequestId: req.GetRequestId()}

	if ack.Code = checkReset(p.GetTalentMgr(), branch); ack.Code != pb_common.ErrCode_OK {
		tlog.Log.Error("[ctl_talent/OnResetTalent] 重置校验失败, pid=%v branch=%v code=%v", uid, branch, ack.Code)
		ctx.CastPlayerMsg(uid, ack)
		return
	}
	talent.Reset(p, branch)
	ack.Data = talent.BuildData(p)
	ctx.CastPlayerMsg(uid, ack)
	tlog.Log.Info("[ctl_talent/OnResetTalent] 天赋重置成功, pid=%v branch=%v", uid, branch)
}

// checkLearn 校验天赋节点存在、未学过、前置节点已学且剩余天赋点足够。
func checkLearn(mgr *talent.Mgr, nodeID, earned int32) pb_common.ErrCode {
	if mgr == nil {
		return pb_common.ErrCode_LOADOUT_UNAVAILABLE
	}
	if !talent.CatalogReady() {
		return pb_common.ErrCode_CONFIG_UNAVAILABLE
	}
	node := glconf.GetTalentNodeCfgNoErr(nodeID)
	if node == nil {
		return pb_common.ErrCode_INVALID_TALENT_NODE
	}
	learned := mgr.GetLearned()
	if learned[nodeID] {
		return pb_common.ErrCode_TALENT_ALREADY_LEARNED
	}
	if !node.GetIsRoot() && !learned[node.GetParentID()] {
		return pb_common.ErrCode_TALENT_PREREQUISITE_MISSING
	}
	if int64(talent.SpentPoints(mgr))+int64(node.GetPointCost()) > int64(earned) {
		return pb_common.ErrCode_INSUFFICIENT_TALENT_POINTS
	}
	return pb_common.ErrCode_OK
}

// checkReset 校验天赋配置已加载且分支有效，branch 为 -1 表示全部分支。
func checkReset(mgr *talent.Mgr, branch int32) pb_common.ErrCode {
	if mgr == nil {
		return pb_common.ErrCode_LOADOUT_UNAVAILABLE
	}
	if !talent.CatalogReady() {
		return pb_common.ErrCode_CONFIG_UNAVAILABLE
	}
	if branch != resetAllBranches && glconf.GetTalentBranchCfgNoErr(branch) == nil {
		return pb_common.ErrCode_INVALID_TALENT_BRANCH
	}
	return pb_common.ErrCode_OK
}
