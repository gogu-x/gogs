package internal

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/gogu-x/gogs/def"
	"github.com/gogu-x/gogs/natsrpc"
	"github.com/gogu-x/gogs/pb/sspb"
	"github.com/gogu-x/tree"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// snapshot 只展示区服统计、任务和审计，账号必须按需查询。
func (s *GMTActor) snapshot(r *webRequest) response {
	counts := map[int]int{}
	nodes := map[int]int{}
	for _, n := range s.nodes {
		if time.Since(n.seen) > 12*time.Second {
			continue
		}
		p := n.presence
		nodes[int(p.GetServer())]++
		counts[int(p.GetServer())] += int(p.GetOnlineCount())
	}
	zones := make([]zone, 0, len(s.zones))
	for _, z := range s.zones {
		z.Nodes, z.Online = nodes[z.ID], counts[z.ID]
		zones = append(zones, z)
	}
	tasks := make([]task, 0, len(s.tasks))
	for _, t := range s.tasks {
		tasks = append(tasks, t)
	}
	logs := s.logs

	sort.Slice(zones, func(i, j int) bool { return zones[i].ID < zones[j].ID })
	sort.Slice(tasks, func(i, j int) bool { return tasks[i].Time > tasks[j].Time })
	return response{data: map[string]any{"id": s.project, "name": s.project, "enabled": true, "servers": zones, "tasks": tasks, "log": logs, "approver": r.approver, "username": r.username}}
}

type accountQuery struct {
	Account string   `json:"account,omitempty"`
	UIDs    []uint64 `json:"uids,omitempty"`
	SID     int      `json:"sid,omitempty"`
}
type lookupResult struct{ rows []role }

// findAccounts 在 HTTP 协程发起平台查询，不占用管理 Actor 的邮箱。
func (s *GMTActor) findAccounts(parent context.Context, q accountQuery) ([]role, error) {
	ctx, cancel := context.WithTimeout(parent, 6*time.Second)
	defer cancel()
	var out struct{ Accounts []role }
	err := s.platform.LookupAccounts(ctx, q, &out)
	return out.Accounts, err
}

// verifyTargets 在提交前批量核实归属，不信任浏览器传入的区服。
func (s *GMTActor) verifyTargets(r *http.Request, msg *webRequest) response {
	var in struct{ Rows []target }
	if json.Unmarshal(msg.body, &in) != nil || len(in.Rows) == 0 || len(in.Rows) > 500 {
		return response{code: "invalid", status: 400}
	}
	q := accountQuery{}
	for _, row := range in.Rows {
		if row.UID == 0 {
			return response{code: "invalid_target", status: 400}
		}
		q.UIDs = append(q.UIDs, row.UID)
	}
	rows, err := s.findAccounts(r.Context(), q)
	if err != nil {
		return response{code: "platform_unavailable", status: 503}
	}
	msg.accounts = make(map[uint64]role, len(rows))
	for _, row := range rows {
		msg.accounts[row.UID] = row
	}
	return response{}
}

// lookup 仅按确切账号或指定 UID 查询。查询结果只随本次请求返回。
func (s *GMTActor) lookup(w http.ResponseWriter, r *http.Request) {
	var q accountQuery
	if json.NewDecoder(r.Body).Decode(&q) != nil {
		http.Error(w, "invalid", 400)
		return
	}
	q.Account = strings.TrimSpace(q.Account)
	if (len(q.UIDs) == 0) == (q.Account == "") || len(q.UIDs) > 50 || slices.Contains(q.UIDs, 0) || len(q.Account) > 128 || q.SID < 0 {
		http.Error(w, "invalid", 400)
		return
	}
	rows, err := s.findAccounts(r.Context(), q)
	if err != nil {
		http.Error(w, "platform_unavailable", 503)
		return
	}
	if len(rows) > 50 {
		http.Error(w, "narrow_query", 400)
		return
	}
	if len(rows) == 0 {
		rows = []role{}
	}
	v, err := tree.Request(s.self, &lookupResult{rows: rows}).AwaitTimeout(5 * time.Second)
	if err != nil {
		http.Error(w, "unavailable", 503)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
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
	for i, row := range q.rows {
		if _, ok := s.zones[row.SID]; !ok {
			finish()
			continue
		}
		keys, _ := s.candidates(row.SID)
		s.locate(target{SID: row.SID, UID: row.UID}, keys, func(key string, online bool) {
			if key == "" {
				finish()
				return
			}
			p := s.nodes[key].presence
			q.rows[i].Online = online
			cmd := &sspb.GMCommand{UID: row.UID, Task: "lookup-" + bson.NewObjectID().Hex(), Line: "player.info"}
			req := &sspb.GMExecuteReq{Auth: &sspb.GMAuth{}, Server: p.GetServer(), Node: p.GetNode(), Command: cmd}
			s.identity.Sign(req, nil)
			err := natsrpc.CallSync(natsrpc.GMTModule(s.project), natsrpc.Game, def.GMT, def.GMT, row.SID, int(p.GetNode()), req, s.self,
				func(_ tree.Context, v any, err error) {
					reply, ok := v.(*sspb.GMExecuteAck)
					if err == nil && ok && s.identity.Verify(reply, req.GetAuth().GetSignature()) && reply.GetCode() == "ok" {
						var detail role
						if json.Unmarshal([]byte(reply.GetOutput()), &detail) == nil && detail.UID == row.UID {
							q.rows[i].Name, q.rows[i].Level, q.rows[i].Available = detail.Name, detail.Level, true
						}
					}
					finish()
				})
			if err != nil {
				finish()
			}
		})
	}
}
