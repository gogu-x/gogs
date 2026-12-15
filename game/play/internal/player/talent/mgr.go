package talent

// Mgr 保存玩家已学习的天赋节点。
// +deepcopy-gen=true
//
//go:generate accessor-gen
type Mgr struct {
	Learned map[int32]bool `bson:"learned"` // 已学天赋节点编号。
}
