package internal

import (
	"fmt"
	"time"

	"github.com/gogu-x/gogs/def"
	"github.com/gogu-x/gogs/natsrpc"
	"github.com/gogu-x/gogs/pb/sspb"
	"github.com/gogu-x/tree"
)

// candidates 只考虑同区服有效节点，免审要求全部节点都是测试服。
func (s *GMTActor) candidates(sid int) ([]string, bool) {
	var keys []string
	test := s.zones[sid].Test
	for key, n := range s.nodes {
		if int(n.presence.GetServer()) == sid && time.Since(n.seen) <= 12*time.Second {
			keys = append(keys, key)
			test = test && n.presence.GetTest()
		}
	}
	return keys, len(keys) > 0 && test
}

// locate 仅向所在区服询问单个 UID。多节点必须全部回执且唯一归属。
func (s *GMTActor) locate(row target, keys []string, done func(string, bool)) {
	left := len(keys)
	if left == 0 {
		done("", false)
		return
	}
	owner := ""
	online, invalid := false, false
	accept := func(key string, reply *sspb.GMLocateAck) {
		if reply == nil {
			invalid = true
		} else if reply.GetResident() || reply.GetOnline() || len(keys) == 1 {
			if owner != "" {
				invalid = true
			}
			owner, online = key, reply.GetOnline()
		}
		left--
		if left == 0 {
			if invalid {
				done("", false)
			} else {
				done(owner, online)
			}
		}
	}
	for _, key := range keys {
		p := s.nodes[key].presence
		req := &sspb.GMLocateReq{Auth: &sspb.GMAuth{}, Server: p.GetServer(), Node: p.GetNode(), UID: row.UID}
		s.identity.Sign(req, nil)
		err := natsrpc.CallSync(natsrpc.GMTModule(s.project), natsrpc.Game, def.GMT, def.GMT, row.SID, int(p.GetNode()), req, s.self, func(_ tree.Context, v any, err error) {
			ack, ok := v.(*sspb.GMLocateAck)
			if err != nil || !ok || ack == nil || !s.identity.Verify(ack, req.GetAuth().GetSignature()) {
				accept(key, nil)
				return
			}
			accept(key, ack)
		})
		if err != nil {
			accept(key, nil)
		}
	}
}

// onPresence 验证来源，返回签名绑定的准入状态。
func (s *GMTActor) onPresence(ctx tree.Context, p *sspb.GMPresenceReq) {
	if !s.identity.Verify(p, nil) || p.GetServer() <= 0 || p.GetNode() < 0 {
		return
	}
	reply := s.heartbeat(p)
	s.identity.Sign(reply, p.GetAuth().GetSignature())
	ctx.Response(reply, nil)
}

// heartbeat 记录区服与节点的归属。
func (s *GMTActor) heartbeat(p *sspb.GMPresenceReq) *sspb.GMPresenceAck {
	z, ok := s.zones[int(p.GetServer())]
	key := fmt.Sprintf("%d/%d", p.GetServer(), p.GetNode())
	s.nodes[key] = node{p, time.Now()}
	return &sspb.GMPresenceAck{Auth: &sspb.GMAuth{}, Known: ok, Open: z.Open}
}
