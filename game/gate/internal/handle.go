package internal

import (
	"github.com/gogu-x/gogs/ipb"
	"github.com/gogu-x/tree"
	"github.com/gogu-x/tree/tlog"
)

// registerGM 注册区服管理消息。
func (g *GateActor) registerGM() {
	g.router.Register(&ipb.GMOnline{}, g.onPresence)
	g.router.Register(&ipb.GMState{}, g.onGMState)
}

// onPresence 从网关会话目录获取实时归属信息。
func (g *GateActor) onPresence(ctx tree.Context, msg any) {
	uid := msg.(*ipb.GMOnline).UID
	state := &ipb.GMOnline{Count: uint32(len(g.sessions))}
	if uid != 0 {
		_, state.Online = g.sessions[uid]
		_, state.Resident = g.playerActors[uid]
	}
	ctx.Response(state, nil)
}

// onGMState 维护时阻止新会话并让现有会话正常下线存盘。
func (g *GateActor) onGMState(ctx tree.Context, msg any) {
	state := msg.(*ipb.GMState)
	if g.maintenance == !state.Open {
		return
	}
	g.maintenance = !state.Open
	tlog.Info("[gate/onGMState] 调整维护状态, maintenance=%v", g.maintenance)
	if g.maintenance {
		for uid, current := range g.sessions {
			g.closeCurrent(ctx, uid, current, "maintenance")
		}
	}
}
