package internal

import (
	"time"

	"github.com/gogu-x/gogs/conf"
	"github.com/gogu-x/gogs/gmt/gm"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// nodeID 返回已绑定的节点号，未绑定时仅用于无需节点号的执行标识。
func (row target) nodeID() int {
	if row.Node != nil {
		return *row.Node
	}
	return 0
}

// identify 为执行明细分配稳定标识，在回执与任务恢复时使用。
func (t *task) identify(id string, ttl time.Duration) {
	t.ID, t.Time, t.ExpiresAt = id, stamp(), time.Now().Add(ttl).Unix()
	for i := range t.Rows {
		row := &t.Rows[i]
		row.ExecutionID = gm.ExecutionID(id, t.Mode, row.SID, row.nodeID(), row.UID)
	}
}

// submit 复核预览并创建任务，旧版仅允许省略范围的玩家请求。
func (s *GMTActor) submit(r *webRequest) response {
	cmd, failure := s.describe(r)
	if failure.code != "" {
		return failure
	}
	if cmd.ReadOnly && !r.input.legacy {
		return response{code: "invalid", status: 400}
	}
	t, code := s.resolve(r, cmd)
	if code != "" {
		return response{code: code, status: 400}
	}
	id, valid := s.checkPreview(t, r.input.Preview)
	if r.input.legacy && r.input.Preview == "" {
		id = "GM-" + bson.NewObjectID().Hex()
	} else if !valid {
		return response{code: "preview_changed", status: 409}
	}
	if previous, exists := s.tasks[id]; exists {
		return response{data: previous}
	}
	t.identify(id, 24*time.Hour)
	t.RowCount = len(t.Rows)
	return s.commit(t, "submit", r.username)
}

// review 仅允许不同身份审批未过期且属于当前环境的任务。
func (s *GMTActor) review(r *webRequest) response {
	t, ok := s.tasks[r.id]
	if !ok || t.Status != pending || t.isExpired() || !t.current() {
		return response{code: "conflict", status: 409}
	}
	if t.Submitter == r.username || !r.user.canView(t) {
		return response{code: "forbidden", status: 403}
	}
	t.Approver = r.username
	switch r.decision {
	case "approve":
		t.Approved, t.Status = true, queued
	case "reject":
		t.Status = rejected
	default:
		return response{code: "invalid", status: 400}
	}
	return s.commit(t, r.decision, r.username)
}

// commit 记录审批状态后才允许调度。
func (s *GMTActor) commit(t task, action, operator string) response {
	if err := s.persistTask(t); err != nil {
		return response{code: "save_failed", status: 503}
	}
	s.audit(entry{Time: stamp(), Type: action, Target: t.ID, Detail: t.Command, Reason: t.Reason, Operator: operator})
	return response{data: t}
}

// current 旧任务仅兼容原项目玩家路径，禁止将过期版本重新解释为新范围。
func (t task) current() bool {
	if t.RowCount == 0 {
		return t.Scope == gm.Player && t.Mode == gm.PerPlayer
	}
	return t.Environment == conf.Env && t.CatalogVersion == gm.CatalogVersion
}

// isExpired 旧版没有过期时间的任务保留原行为。
func (t task) isExpired() bool { return t.ExpiresAt > 0 && time.Now().Unix() >= t.ExpiresAt }

// updateStatus 只在全部执行明细终结后汇总，优先标记待人工核实。
func (t *task) updateStatus() {
	ok, overdue, unknown := 0, 0, false
	for _, row := range t.Rows {
		switch row.Result {
		case queued, sending:
			// 过期或重启恢复可能逐条更新明细，不能把其余待审批目标变成可执行。
			if t.Status != pending {
				t.Status = queued
			}
			return
		case uncertain:
			unknown = true
		case expired:
			overdue++
		case "ok":
			ok++
		}
	}
	switch {
	case unknown:
		t.Status = uncertain
	case ok == len(t.Rows):
		t.Status = completed
	case ok > 0:
		t.Status = partial
	case overdue == len(t.Rows):
		t.Status = expired
	default:
		t.Status = failed
	}
}

// recoverDispatch 将重启前已下发的目标标记为待核实，禁止自动补发。
func (t *task) recoverDispatch() {
	if t.Status != queued && t.Status != pending {
		return
	}
	for i, row := range t.Rows {
		if row.Result == sending {
			t.Rows[i].Result = uncertain
		}
	}
	t.updateStatus()
}
