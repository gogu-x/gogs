package player

// GMReceipt 保存一次成功写入的指令摘要及原始结果，与玩家数据一同存盘。
// +deepcopy-gen=true
type GMReceipt struct {
	Digest    [32]byte `bson:"digest"`
	Output    string   `bson:"output"`
	ExpiresAt int64    `bson:"expires_at,omitempty"`
}

// GetGMReceipt 按执行编号查找玩家已经处理过的 GM 写指令。
func (p *Player) GetGMReceipt(id string) (GMReceipt, bool) {
	receipt, ok := p.GMReceipts[id]
	return receipt, ok
}

// RecordGMReceipt 保存本次执行结果并清理已过期的回执，无截止时间的旧指令保留。
func (p *Player) RecordGMReceipt(id string, receipt GMReceipt, now int64) {
	if p.GMReceipts == nil {
		p.GMReceipts = make(map[string]GMReceipt)
	}
	for key, previous := range p.GMReceipts {
		if previous.ExpiresAt > 0 && previous.ExpiresAt <= now {
			delete(p.GMReceipts, key)
		}
	}
	p.GMReceipts[id] = receipt
}
