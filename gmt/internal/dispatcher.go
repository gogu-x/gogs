package internal

import (
	"fmt"
	"strconv"
	"time"

	"github.com/gogu-x/gogs/conf"
	"github.com/gogu-x/gogs/def"
	"github.com/gogu-x/gogs/gmt/gm"
	"github.com/gogu-x/gogs/natsrpc"
	"github.com/gogu-x/gogs/pb/sspb"
	"github.com/gogu-x/tree"
)

// nodeKey 与节点心跳的区服和节点标识保持一致。
func nodeKey(sid, node int) string { return fmt.Sprintf("%d/%d", sid, node) }

// nodeKey 返回确切区服和节点的 RPC 路由键，节点号允许为 0。
func (row target) nodeKey() string {
	if row.Node == nil {
		return ""
	}
	return nodeKey(row.SID, *row.Node)
}

// invoke 只向已定位的节点发出一次签名调用，写入结果无法确认时交由人工核实。
func (s *GMTActor) invoke(t task, row target, read bool, done func(string, string)) {
	line := t.Command
	if row.Expected != nil {
		line += " " + strconv.FormatInt(*row.Expected, 10)
	}
	deadline := t.ExpiresAt
	if deadline == 0 {
		deadline = time.Now().Add(time.Minute).Unix()
	}
	cmd := &sspb.GMCommand{Task: t.ID, UID: row.UID, Line: line, Scope: string(t.Scope), ExecutionId: row.ExecutionID,
		Environment: conf.Env, CatalogVersion: gm.CatalogVersion, ExpiresAt: deadline, RequireAuthority: t.Mode == gm.PerServer, ReadOnly: read || t.ReadOnly}
	req := &sspb.GMExecuteReq{Auth: &sspb.GMAuth{}, Server: int32(row.SID), Node: int32(row.nodeID()), Command: cmd}
	s.identity.Sign(req, nil)
	timeout, failure := 12*time.Second, uncertain
	if read {
		timeout, failure = 2*time.Second, "unavailable"
	}
	err := natsrpc.CallWithTimeout(natsrpc.GMTModule(s.project), natsrpc.Game, def.GMT, def.GMT, row.SID, row.nodeID(), req, s.self, timeout,
		func(_ tree.Context, v any, err error) {
			reply, ok := v.(*sspb.GMExecuteAck)
			if err != nil || !ok || reply == nil || !s.identity.Verify(reply, req.GetAuth().GetSignature()) ||
				reply.GetCode() == "" || reply.GetCode() == "retry" || reply.GetCode() == queued || reply.GetCode() == sending {
				done(failure, "")
				return
			}
			done(reply.GetCode(), reply.GetOutput())
		})
	if err != nil {
		done(failure, "")
	}
}
