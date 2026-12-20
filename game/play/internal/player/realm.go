package player

// RealmProgress 按入口内稳定点号保存进度，不存坐标、怪物组或迷雾快照。
// +deepcopy-gen=true
type RealmProgress struct {
	Cleared map[int32]bool `bson:"cleared,omitempty"`
	Claimed map[int32]bool `bson:"claimed,omitempty"`
}

// GetRealmProgress 读取指定入口的探索进度，首次探索从空进度开始。
func (p *Player) GetRealmProgress(id string) *RealmProgress {
	if saved := p.Realms[id]; saved != nil {
		return saved
	}
	return &RealmProgress{}
}

// RecordRealmPoint 仅在击杀或奖励发放成功后记录点号，与本次玩家数据一并存盘。
func (p *Player) RecordRealmPoint(id string, pointID int32, chest bool) {
	if p.Realms == nil {
		p.Realms = make(map[string]*RealmProgress)
	}
	state := p.GetRealmProgress(id)
	p.Realms[id] = state
	if chest {
		if state.Claimed == nil {
			state.Claimed = make(map[int32]bool)
		}
		state.Claimed[pointID] = true
	} else {
		if state.Cleared == nil {
			state.Cleared = make(map[int32]bool)
		}
		state.Cleared[pointID] = true
	}
	p.MarkDirty()
}
