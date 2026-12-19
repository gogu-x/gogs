package internal

import (
	"encoding/json"
	"time"

	"github.com/gogu-x/gogs/conf"
	"github.com/gogu-x/gogs/gmt/gm"
	"github.com/gogu-x/gogs/pb/sspb"
	"github.com/gogu-x/tree"
	"github.com/gogu-x/tree/tlog"
	"go.mongodb.org/mongo-driver/v2/bson"
)

type dispatch struct{}

// register 统一注册业务消息和平台同步结果。
func (s *GMTActor) register() {
	tree.RegisterFunc(&s.handlers, &sspb.GMPresenceReq{}, s.onPresence)
	tree.RegisterFunc(&s.handlers, &webRequest{}, s.onWeb)
	tree.RegisterFunc(&s.handlers, &syncZones{}, s.onSyncZones)
	tree.RegisterFunc(&s.handlers, &zoneResult{}, s.onZoneResult)
	tree.RegisterFunc(&s.handlers, &lookupResult{}, s.onLookup)
	tree.RegisterFunc(&s.handlers, &dispatch{}, s.dispatch)
}

// HandleMessage 分发本地管理请求和区服上报。
func (s *GMTActor) HandleMessage(ctx tree.Context, msg any) { s.handlers.Route(ctx, msg) }

// onPresence 验证来源，返回签名绑定的准入状态。
func (s *GMTActor) onPresence(ctx tree.Context, p *sspb.GMPresenceReq) {
	if !s.identity.Verify(p, nil) || (p.GetEnvironment() != "" && p.GetEnvironment() != conf.Env) || p.GetServer() <= 0 || p.GetNode() < 0 {
		return
	}
	reply := s.heartbeat(p)
	s.identity.Sign(reply, p.GetAuth().GetSignature())
	ctx.Response(reply, nil)
}

// onWeb 在管理 Actor 上下文中执行已认证的操作。
func (s *GMTActor) onWeb(ctx tree.Context, r *webRequest) {
	result := r.action(r)
	if result.async == nil {
		ctx.Response(result, nil)
		return
	}
	envelope := ctx.RequestEnvelope()
	result.async(func(reply response) { envelope.Respond(reply, nil) })
}

// onSyncZones 定期重试尚未确认的准入变更。
func (s *GMTActor) onSyncZones(_ tree.Context, _ *syncZones) {
	for _, z := range s.zones {
		if z.Pending {
			s.publish(z)
		}
	}
}

// onZoneResult 只确认当前版本，失败时等待下次重试。
func (s *GMTActor) onZoneResult(_ tree.Context, result *zoneResult) {
	id := result.sent.ID
	delete(s.syncing, id)
	current := s.zones[id]
	if current.Version != result.sent.Version {
		s.publish(current)
		return
	}
	if result.err != nil {
		tlog.Error("[gmt/zone] 准入同步失败, sid=%v", id)
		return
	}
	if err := s.store.confirmZone(s.run, current); err != nil {
		tlog.Error("[gmt/zone] 保存同步状态失败, sid=%v err=%v", id, err)
		return
	}
	current.Pending = false
	s.zones[id] = current
}

// onLookup 通过目标 Game 查询实时角色，节点不可达时只返回已确认的账号信息。
func (s *GMTActor) onLookup(ctx tree.Context, q *lookupResult) {
	request := ctx.RequestEnvelope()
	left := len(q.rows)
	if left == 0 {
		request.Respond(q.rows, nil)
		return
	}
	finish := func() {
		left--
		if left == 0 {
			request.Respond(q.rows, nil)
		}
	}
	t := task{Mode: gm.PerPlayer, Scope: gm.Player, Command: "player.info", Rows: make([]target, len(q.rows))}
	for i, row := range q.rows {
		t.Rows[i] = target{SID: row.SID, UID: row.UID}
	}
	t.identify("lookup-"+bson.NewObjectID().Hex(), 5*time.Second)
	for i, row := range q.rows {
		if _, ok := s.zones[row.SID]; !ok {
			finish()
			continue
		}
		s.readPlayer(t, &t.Rows[i], func(online bool, code, output string) {
			q.rows[i].Online = online
			var detail role
			if code == "ok" && json.Unmarshal([]byte(output), &detail) == nil && detail.UID == row.UID {
				q.rows[i].Name, q.rows[i].Level, q.rows[i].Available = detail.Name, detail.Level, true
			}
			finish()
		})
	}
}

// dispatch 收到定时消息后调度当前环境尚未完成的任务。
func (s *GMTActor) dispatch(_ tree.Context, _ *dispatch) {
	s.dispatchPending()
}
