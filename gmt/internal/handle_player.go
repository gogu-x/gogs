package internal

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/gogu-x/gogs/gmt/gm"
	"github.com/gogu-x/tree"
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
		if r.user.canView(t) {
			tasks = append(tasks, t)
		}
	}
	logs := s.logs
	if r.user.Permissions != nil {
		logs = make([]entry, 0, len(s.logs))
		for _, e := range s.logs {
			switch e.Type {
			case "zone_create", "zone_update", "maintenance", "open":
			case "query":
				if e.Permission == "" || !r.user.allows(e.Permission) {
					continue
				}
			default:
				if !r.user.canView(s.tasks[e.Target]) {
					continue
				}
			}
			logs = append(logs, e)
		}
	}

	sort.Slice(zones, func(i, j int) bool { return zones[i].ID < zones[j].ID })
	sort.Slice(tasks, func(i, j int) bool { return tasks[i].Time > tasks[j].Time })
	return response{data: map[string]any{"id": s.project, "name": s.project, "enabled": true, "servers": zones, "tasks": tasks, "log": logs, "approver": r.approver, "username": r.username}}
}

// canView 使用与指令入口相同的权限过滤存档任务及其审计明细。
func (u centerUser) canView(t task) bool {
	if u.Permissions == nil {
		return true
	}
	name, _, code := gm.Split(t.Command)
	return code == "" && u.allows(name)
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

// lookup 仅按确切账号或指定 UID 查询。查询结果只随本次请求返回。
func (s *GMTActor) lookup(w http.ResponseWriter, r *http.Request) {
	if !r.Context().Value(identityKey{}).(centerUser).allows("player.info") {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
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
