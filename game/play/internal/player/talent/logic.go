package talent

import (
	"strconv"

	"github.com/gogu-x/gogs/game/play/internal/player/attr"
	"github.com/gogu-x/gogs/glconf"
)

// Learn 把指定天赋节点标记为已学并加入该节点的属性词条，调用前须由 ctl 完成校验。
func Learn(p Player, nodeID int32) {
	mgr := p.GetTalentMgr()
	learned := mgr.GetLearned()
	if learned == nil {
		learned = rootNodes()
		mgr.SetLearned(learned)
	}
	learned[nodeID] = true
	p.GetAttrMgr().Set(source(nodeID), nodeBuffs(nodeID))
	p.MarkDirty()
}

// Reset 清除指定分支的已学节点并删除其属性词条，branch 为 -1 时清除全部分支，再补回根节点，调用前须由 ctl 完成校验。
func Reset(p Player, branch int32) {
	mgr, attrs := p.GetTalentMgr(), p.GetAttrMgr()
	learned := mgr.GetLearned()
	if learned == nil {
		learned = make(map[int32]bool)
		mgr.SetLearned(learned)
	}
	for nodeID := range learned {
		node := glconf.GetTalentNodeCfgNoErr(nodeID)
		if branch == -1 || (node != nil && node.GetBranchID() == branch) {
			delete(learned, nodeID)
			attrs.Remove(source(nodeID))
		}
	}
	for _, nodeID := range glconf.GetTalentCatalog().GetRoots() {
		learned[nodeID] = true
		attrs.Set(source(nodeID), nodeBuffs(nodeID))
	}
	p.MarkDirty()
}

// RebuildAttrs 按当前已学节点重建全部天赋属性词条，玩家加载时调用。
func RebuildAttrs(p Player) {
	attrs := p.GetAttrMgr()
	attrs.RemoveKind(attr.KindTalent)
	for nodeID, learned := range p.GetTalentMgr().GetLearned() {
		if learned {
			attrs.Set(source(nodeID), nodeBuffs(nodeID))
		}
	}
}

// nodeBuffs 返回天赋节点配置的属性词条，节点配置缺失时返回空 map。
func nodeBuffs(nodeID int32) map[int32]int64 {
	return glconf.ConfigBuffs(glconf.GetTalentNodeCfgNoErr(nodeID).GetBuffs())
}

// source 返回天赋节点对应的属性词条来源。
func source(nodeID int32) attr.Source {
	return attr.Source{Kind: attr.KindTalent, ID: strconv.Itoa(int(nodeID))}
}
