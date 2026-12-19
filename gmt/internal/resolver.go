package internal

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/gogu-x/gogs/conf"
	"github.com/gogu-x/gogs/gmt/gm"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// commandInput 只接受业务目标，节点、执行编号、审批策略一律由服务端生成。
type commandInput struct {
	Scope   gm.Scope
	Command string
	Rows    []struct {
		UID uint64
		SID int
	}
	Servers []int
	Reason  string
	Preview string
	legacy  bool
}

// allows 兼容原有两种角色，中心显式提供权限列表后按指令收紧权限。
func (u centerUser) allows(permission string) bool {
	return u.Permissions == nil || slices.Contains(u.Permissions, permission)
}

// verifyTargets 在 HTTP 协程查询玩家归属，区服和全服指令不依赖平台账号查询。
func (s *GMTActor) verifyTargets(r *http.Request, msg *webRequest) response {
	in := &msg.input
	if json.Unmarshal(msg.body, in) != nil {
		return response{code: "invalid", status: 400}
	}
	if in.Scope == "" && len(in.Rows) > 0 {
		in.Scope, in.legacy = gm.Player, true
	}
	name, _, code := gm.Split(in.Command)
	if code != "" {
		return response{code: code, status: 400}
	}
	if !msg.user.allows(name) {
		return response{code: "forbidden", status: 403}
	}
	in.Command = strings.Join(strings.Fields(in.Command), " ")
	in.Reason = strings.TrimSpace(in.Reason)
	if len(in.Reason) > 1024 || in.legacy && in.Reason == "" {
		return response{code: "invalid", status: 400}
	}
	if in.Scope != gm.Player {
		if (in.Scope != gm.Server && in.Scope != gm.Global) || len(in.Rows) > 0 || (in.Scope == gm.Global) != (len(in.Servers) == 0) {
			return response{code: "invalid_target", status: 400}
		}
		return response{}
	}
	if len(in.Rows) == 0 || len(in.Rows) > 500 || len(in.Servers) > 0 {
		return response{code: "invalid_target", status: 400}
	}
	seen := map[uint64]bool{}
	q := accountQuery{}
	for _, row := range in.Rows {
		if row.UID == 0 || row.SID <= 0 || seen[row.UID] {
			return response{code: "invalid_target", status: 400}
		}
		seen[row.UID] = true
		q.UIDs = append(q.UIDs, row.UID)
	}
	msg.accounts = make(map[uint64]role, len(q.UIDs))
	for batch := range slices.Chunk(q.UIDs, 50) {
		rows, err := s.findAccounts(r.Context(), accountQuery{UIDs: batch})
		if err != nil {
			return response{code: "platform_unavailable", status: 503}
		}
		for _, row := range rows {
			if _, exists := msg.accounts[row.UID]; exists || !slices.Contains(batch, row.UID) {
				return response{code: "invalid_target", status: 400}
			}
			msg.accounts[row.UID] = row
		}
	}
	return response{}
}

// zoneIDs 将全服范围展开为当前项目的区服目录，排序以便重复检查预览。
func (s *GMTActor) zoneIDs(in commandInput) []int {
	ids := slices.Clone(in.Servers)
	if in.Scope == gm.Global {
		for id := range s.zones {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	for i, id := range ids {
		if id <= 0 || s.zones[id].ID != id || i > 0 && id == ids[i-1] {
			return nil
		}
	}
	return ids
}

// compatible 确保执行节点与当前后台使用同一环境和指令版本。
func compatible(n node) bool {
	return n.presence.GetEnvironment() == conf.Env && n.presence.GetCatalogVersion() == gm.CatalogVersion
}

// authority 只选择明确配置且唯一有效的区服负责节点，节点缺席时不自动选主。
func (s *GMTActor) authority(keys []string) string {
	owner := ""
	for _, key := range keys {
		if s.nodes[key].presence.GetAuthority() {
			if owner != "" {
				return ""
			}
			owner = key
		}
	}
	return owner
}

// resolve 生成冻结的目标列表，预览和提交均重新检查目标与审批条件。
func (s *GMTActor) resolve(r *webRequest, cmd gm.Command) (task, string) {
	in := r.input
	t := task{Scope: in.Scope, Mode: cmd.Mode, ReadOnly: cmd.ReadOnly, Environment: conf.Env, CatalogVersion: gm.CatalogVersion,
		Submitter: r.username, Command: in.Command, Reason: in.Reason, Status: queued}
	if cmd.Mode == gm.Once {
		t.Rows = []target{{Result: queued}}
		return t, ""
	}
	if cmd.Mode == gm.PerPlayer {
		for _, row := range in.Rows {
			p, ok := r.accounts[row.UID]
			if !ok || p.SID != row.SID || s.zones[row.SID].ID == 0 {
				return task{}, "invalid_target"
			}
			_, test := s.candidates(row.SID)
			if (cmd.NeedApprove || in.legacy) && !test {
				t.Status = pending
			}
			t.Rows = append(t.Rows, target{UID: row.UID, SID: row.SID, Result: queued})
		}
		return t, ""
	}
	ids := s.zoneIDs(in)
	if len(ids) == 0 {
		return task{}, "invalid_target"
	}
	for _, sid := range ids {
		keys, test := s.candidates(sid)
		if !cmd.ReadOnly && (in.Scope == gm.Global || cmd.NeedApprove && !test) {
			t.Status = pending
		}
		if cmd.Mode == gm.PerServer {
			row := target{SID: sid, Result: queued}
			if !isLocalQuery(cmd.Name) {
				key := s.authority(keys)
				if key == "" || !compatible(s.nodes[key]) {
					return task{}, "authority_unavailable"
				}
				nodeID := int(s.nodes[key].presence.GetNode())
				row.Node = &nodeID
			}
			t.Rows = append(t.Rows, row)
			continue
		}
		// 已知但心跳过期的节点也要显示在实时查询中，不能将缺席当作零人。
		var stale []int
		for _, n := range s.nodes {
			if int(n.presence.GetServer()) == sid && !slices.Contains(keys, nodeKey(sid, int(n.presence.GetNode()))) {
				stale = append(stale, int(n.presence.GetNode()))
			}
		}
		if len(stale) > 0 && !cmd.ReadOnly {
			return task{}, "node_unavailable"
		}
		slices.Sort(stale)
		for _, id := range stale {
			t.Rows = append(t.Rows, target{SID: sid, Node: &id, Result: "node_unavailable"})
		}
		if len(keys) == 0 && len(stale) == 0 {
			if !cmd.ReadOnly {
				return task{}, "node_unavailable"
			}
			t.Rows = append(t.Rows, target{SID: sid, Result: "node_unavailable"})
		}
		for _, key := range keys {
			current := s.nodes[key]
			if !cmd.ReadOnly && !compatible(current) {
				return task{}, "node_unavailable"
			}
			nodeID := int(current.presence.GetNode())
			t.Rows = append(t.Rows, target{SID: sid, Node: &nodeID, Result: queued})
		}
	}
	return t, ""
}

// previewDigest 将项目、操作者、参数、环境、目标及审批条件绑定到同一份预览。
func (s *GMTActor) previewDigest(t task, token string) string {
	mac := hmac.New(sha256.New, []byte(s.identity.Secret))
	_ = json.NewEncoder(mac).Encode([]any{"gmt-preview", s.project, token, t.CatalogVersion, t})
	return hex.EncodeToString(mac.Sum(nil))
}

// preview 为本次预览分配一次性编号，重复确认同一预览只能生成一条任务。
func (s *GMTActor) preview(r *webRequest) response {
	cmd, failure := s.describe(r)
	if failure.code != "" {
		return failure
	}
	t, code := s.resolve(r, cmd)
	if code != "" {
		return response{code: code, status: 400}
	}
	token := bson.NewObjectID().Hex()
	t.Preview = token + "." + s.previewDigest(t, token)
	return response{data: t}
}

// checkPreview 验证短期凭证，预览内容变化时要求操作员再次确认。
func (s *GMTActor) checkPreview(t task, signed string) (string, bool) {
	token, signature, ok := strings.Cut(signed, ".")
	id, err := bson.ObjectIDFromHex(token)
	if !ok || err != nil || time.Since(id.Timestamp()) > 5*time.Minute || !hmac.Equal([]byte(signature), []byte(s.previewDigest(t, token))) {
		return "", false
	}
	return "GM-" + token, true
}
