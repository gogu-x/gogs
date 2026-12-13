package cmd

import (
	"github.com/gogu-x/gogs/conf"
	"github.com/gogu-x/gogs/def"
	"github.com/gogu-x/gogs/ipb"
	"github.com/gogu-x/gogs/natsrpc"
	"github.com/gogu-x/gogs/pb/sspb"
	"github.com/gogu-x/tree"
)

// register 注册心跳与管理指令。
func (a *GMActor) register() {
	tree.RegisterFunc(&a.router, &heartbeat{}, a.report)
	tree.RegisterFunc(&a.router, &sspb.GMLocateReq{}, a.locate)
	tree.RegisterFunc(&a.router, &sspb.GMExecuteReq{}, a.execute)
}

// HandleMessage 按消息类型分发。
func (a *GMActor) HandleMessage(ctx tree.Context, msg any) { a.router.Route(ctx, msg) }

// report 获取本地在线人数，异步拉取本项目的区服状态。
func (a *GMActor) report(ctx tree.Context, _ *heartbeat) {
	gate, ok := ctx.Lookup(def.GameGate)
	if !ok {
		return
	}
	ctx.RequestCallback(gate, &ipb.GMOnline{}, func(ctx tree.Context, v any, err error) {
		online, ok := v.(*ipb.GMOnline)
		if !ok || err != nil {
			return
		}
		p := &sspb.GMPresenceReq{Auth: &sspb.GMAuth{}, Server: int32(conf.ServerID), Node: int32(conf.NodeId), Test: conf.GameIsTest, OnlineCount: online.Count}
		a.identity.Sign(p, nil)
		_ = natsrpc.CallSync(natsrpc.Game, natsrpc.GMTModule(a.identity.Project), def.GMT, def.GMT, 0, 0, p, ctx.Self(),
			func(ctx tree.Context, v any, err error) {
				state, ok := v.(*sspb.GMPresenceAck)
				if err == nil && ok && a.identity.Verify(state, p.GetAuth().GetSignature()) && state.GetKnown() {
					ctx.Send(gate, &ipb.GMState{Open: state.GetOpen()})
				}
			})
	})
}

// locate 查询本机网关目录，不唤醒玩家。
func (a *GMActor) locate(ctx tree.Context, msg *sspb.GMLocateReq) {
	req := ctx.RequestEnvelope()
	if req == nil || !a.identity.Verify(msg, nil) || int(msg.GetServer()) != conf.ServerID || int(msg.GetNode()) != conf.NodeId || msg.GetUID() == 0 {
		return
	}
	gate, ok := ctx.Lookup(def.GameGate)
	if !ok {
		return
	}
	ctx.RequestCallback(gate, &ipb.GMOnline{UID: msg.GetUID()}, func(_ tree.Context, v any, err error) {
		state, ok := v.(*ipb.GMOnline)
		if !ok || err != nil || state == nil {
			return
		}
		reply := &sspb.GMLocateAck{Auth: &sspb.GMAuth{}, Resident: state.Resident, Online: state.Online}
		a.identity.Sign(reply, msg.GetAuth().GetSignature())
		req.Respond(reply, nil)
	})
}

// execute 先校验项目与节点，再由游戏网关投递，存盘回执使用原请求签名关联。
func (a *GMActor) execute(ctx tree.Context, msg *sspb.GMExecuteReq) {
	req := ctx.RequestEnvelope()
	if req == nil || !a.identity.Verify(msg, nil) || int(msg.GetServer()) != conf.ServerID || int(msg.GetNode()) != conf.NodeId || msg.GetCommand().GetUID() == 0 {
		return
	}
	reply := func(result *sspb.GMExecuteAck) {
		result.Auth = &sspb.GMAuth{}
		a.identity.Sign(result, msg.GetAuth().GetSignature())
		req.Respond(result, nil)
	}
	gate, ok := ctx.Lookup(def.GameGate)
	if !ok {
		reply(&sspb.GMExecuteAck{Code: "retry"})
		return
	}
	cmd := msg.GetCommand()
	ctx.RequestCallback(gate, &ipb.DeliverToPlayer{UID: cmd.GetUID(), Payload: cmd}, func(_ tree.Context, v any, err error) {
		result, ok := v.(*sspb.GMExecuteAck)
		if !ok || err != nil || result == nil {
			result = &sspb.GMExecuteAck{Code: "retry"}
		}
		reply(result)
	})
}
