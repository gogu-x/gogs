package tower

// Player 提供爬塔模块需要的玩家内存数据。
type Player interface {
	GetUID() uint64
	GetTowerMgr() *Mgr
	MarkDirty()
}

// Advance 把玩家爬塔层数推进一层并返回推进前后的层数，调用前须由 ctl 完成结算校验。
func Advance(p Player) (before, after int32) {
	mgr := p.GetTowerMgr()
	before = mgr.GetLayer()
	after = before + 1
	mgr.SetLayer(after)
	p.MarkDirty()
	return before, after
}
