package talent

// HasLearned 判断指定天赋节点是否已学习。
func (mgr *Mgr) HasLearned(nodeID int32) bool { return mgr.GetLearned()[nodeID] }

// LearnedNodes 返回全部已学节点的编号，不暴露存档中的映射。
func (mgr *Mgr) LearnedNodes() []int32 {
	learned := mgr.GetLearned()
	nodes := make([]int32, 0, len(learned))
	for id, ok := range learned {
		if ok {
			nodes = append(nodes, id)
		}
	}
	return nodes
}

// New 创建已记录指定初始节点的天赋存档。
func New(roots []int32) *Mgr { return &Mgr{Learned: learnedMap(roots)} }

// learnedMap 将初始节点编号写入新的学习记录。
func learnedMap(ids []int32) map[int32]bool {
	learned := make(map[int32]bool, len(ids))
	for _, id := range ids {
		learned[id] = true
	}
	return learned
}

// RecordLearned 写入已学习的节点，旧存档没有节点表时同时初始化根节点。
func (mgr *Mgr) RecordLearned(id int32, roots []int32) {
	learned := mgr.GetLearned()
	if learned == nil {
		learned = learnedMap(roots)
		mgr.SetLearned(learned)
	}
	learned[id] = true
}

// ResetNodes 删除匹配的存档记录并恢复指定根节点，返回被移除的编号供属性同步。
func (mgr *Mgr) ResetNodes(matches func(int32) bool, roots []int32) []int32 {
	learned := mgr.GetLearned()
	if learned == nil {
		mgr.SetLearned(learnedMap(roots))
		return nil
	}
	var removed []int32
	for id := range learned {
		if matches(id) {
			delete(learned, id)
			removed = append(removed, id)
		}
	}
	for _, id := range roots {
		learned[id] = true
	}
	return removed
}
