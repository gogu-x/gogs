package talent

import (
	"strconv"

	"github.com/gogu-x/gogs/def"
	"github.com/gogu-x/gogs/game/play/internal/logic/task"
	"github.com/gogu-x/gogs/game/play/internal/player"
	"github.com/gogu-x/gogs/game/play/internal/player/attr"
	"github.com/gogu-x/gogs/glconf"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
)

// resetAllBranches 是协议约定的重置全部分支标记。
const resetAllBranches = -1

// Learn 学习天赋节点并同步该节点的属性加成。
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
	p.GetAttrMgr().Set(source(nodeID), nodeBuffs(nodeID))
	p.MarkDirty()
	task.Publish(p, task.Event{Goal: def.TaskLearnTalent, Count: 1})
	return pb_common.ErrCode_OK
}

// Reset 重置天赋分支并同步被移除节点和免费根节点的属性。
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
	removed := mgr.ResetNodes(func(id int32) bool {
		node := glconf.GetTalentNodeCfgNoErr(id)
		return branch == resetAllBranches || (node != nil && node.GetBranchID() == branch)
	}, roots)
	attrs := p.GetAttrMgr()
	for _, nodeID := range removed {
		attrs.Remove(source(nodeID))
	}
	for _, nodeID := range roots {
		attrs.Set(source(nodeID), nodeBuffs(nodeID))
	}
	p.MarkDirty()
	return pb_common.ErrCode_OK
}

// RebuildAttrs 根据玩家当前已学天赋重建属性加成。
func RebuildAttrs(p *player.Player) {
	attrs := p.GetAttrMgr()
	attrs.RemoveKind(attr.KindTalent)
	for _, nodeID := range p.GetTalentMgr().LearnedNodes() {
		attrs.Set(source(nodeID), nodeBuffs(nodeID))
	}
}

// nodeBuffs 返回指定天赋节点的属性词条。
func nodeBuffs(nodeID int32) map[int32]int64 {
	return glconf.ConfigBuffs(glconf.GetTalentNodeCfgNoErr(nodeID).GetBuffs())
}

// source 返回天赋节点对应的属性来源。
func source(nodeID int32) attr.Source {
	return attr.Source{Kind: attr.KindTalent, ID: strconv.Itoa(int(nodeID))}
}
