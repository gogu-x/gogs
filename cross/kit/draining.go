package kit

import "github.com/gogu-x/tree"

// DrainTracker 维护跨服玩法管理器的开服就绪与停服摘流（等待存量短局房间清空）状态。
type DrainTracker struct {
	opened       bool
	draining     bool
	closingReply *tree.Envelope
}

// MarkOpened 标记服务已进入可对外创建房间的运行状态。
func (d *DrainTracker) MarkOpened() {
	d.opened = true
	d.draining = false
}

// CanAcceptNew 报告当前是否允许创建新房间（已开服且未处于停服摘流中）。
func (d *DrainTracker) CanAcceptNew() bool {
	return d.opened && !d.draining
}

// IsDraining 报告当前是否处于停服摘流等待阶段。
func (d *DrainTracker) IsDraining() bool {
	return d.draining
}

// BeginDrain 进入停服摘流状态；若当前无活跃房间则立即应答关服事件，否则待活跃数归零后应答。
func (d *DrainTracker) BeginDrain(ctx tree.Context, activeCount int) {
	d.draining = true
	if activeCount <= 0 {
		ctx.Response(nil, nil)
		return
	}
	if env := ctx.RequestEnvelope(); env != nil {
		d.closingReply = env
		return
	}
	ctx.Response(nil, nil)
}

// OnActiveChanged 在活跃房间数量变化时检查是否可以完成停服摘流应答。
func (d *DrainTracker) OnActiveChanged(activeCount int) {
	if d.draining && activeCount <= 0 && d.closingReply != nil {
		reply := d.closingReply
		d.closingReply = nil
		reply.Respond(nil, nil)
	}
}
