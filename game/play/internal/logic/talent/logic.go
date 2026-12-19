package talent

import (
	"github.com/gogu-x/gogs/def"
	"github.com/gogu-x/gogs/game/play/internal/logic/task"
	"github.com/gogu-x/gogs/game/play/internal/player"
	"github.com/gogu-x/gogs/glconf"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
)

// resetAllBranches 是协议约定的重置全部分支标记。
const resetAllBranches = -1

// Learn 校验前置节点和天赋点后学习天赋节点。
func Learn(p *player.Player, nodeID int32) pb_common.ErrCode {
	mgr := p.GetTalentMgr()
	if mgr == nil {
		return pb_common.ErrCode_LOADOUT_UNAVAILABLE
	}
	if !catalogReady() {
		return pb_common.ErrCode_CONFIG_UNAVAILABLE
	}
	node := glconf.GetTalentNodeCfgNoErr(nodeID)
	if node == nil {
		return pb_common.ErrCode_INVALID_TALENT_NODE
	}
	if mgr.HasLearned(nodeID) {
		return pb_common.ErrCode_TALENT_ALREADY_LEARNED
	}
	if !node.GetIsRoot() && !mgr.HasLearned(node.GetParentID()) {
		return pb_common.ErrCode_TALENT_PREREQUISITE_MISSING
	}
	if int64(spentPoints(mgr))+int64(node.GetPointCost()) > int64(PlayerEarnedPoints(p)) {
		return pb_common.ErrCode_INSUFFICIENT_TALENT_POINTS
	}
	mgr.RecordLearned(nodeID, glconf.GetTalentCatalog().GetRoots())
	p.MarkDirty()
	task.Publish(p, task.Event{Goal: def.TaskLearnTalent, Count: 1})
	return pb_common.ErrCode_OK
}

// Reset 重置指定天赋分支并保留免费根节点。
func Reset(p *player.Player, branch int32) pb_common.ErrCode {
	mgr := p.GetTalentMgr()
	if mgr == nil {
		return pb_common.ErrCode_LOADOUT_UNAVAILABLE
	}
	if !catalogReady() {
		return pb_common.ErrCode_CONFIG_UNAVAILABLE
	}
	if branch != resetAllBranches && glconf.GetTalentBranchCfgNoErr(branch) == nil {
		return pb_common.ErrCode_INVALID_TALENT_BRANCH
	}
	roots := glconf.GetTalentCatalog().GetRoots()
	mgr.ResetNodes(func(id int32) bool {
		node := glconf.GetTalentNodeCfgNoErr(id)
		return branch == resetAllBranches || (node != nil && node.GetBranchID() == branch)
	}, roots)
	p.MarkDirty()
	return pb_common.ErrCode_OK
}
