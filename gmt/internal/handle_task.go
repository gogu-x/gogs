package internal

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/gogu-x/gogs/def"
	"github.com/gogu-x/gogs/natsrpc"
	"github.com/gogu-x/gogs/pb/sspb"
	"github.com/gogu-x/tree"
	"github.com/gogu-x/tree/tlog"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// submit 根据账号实际所属区服校验任务目标和测试服免审条件。
func (s *GMTActor) submit(r *webRequest) response {
	var in struct {
		Rows    []target
		Command string
		Reason  string
	}
	if json.Unmarshal(r.body, &in) != nil || len(in.Rows) == 0 || len(in.Rows) > 500 || strings.TrimSpace(in.Reason) == "" {
		return response{code: "invalid", status: 400}
	}
	line := strings.TrimSpace(in.Command)
	if line == "" || len(line) > 512 || strings.ContainsAny(line, "\r\n\x00") {
		return response{code: "invalid", status: 400}
	}
	t := task{ID: "GM-" + bson.NewObjectID().Hex(), Time: stamp(), Command: line, Reason: strings.TrimSpace(in.Reason), Status: queued}
	seen := map[uint64]bool{}
	for _, input := range in.Rows {
		uid := input.UID
		p, ok := r.accounts[uid]
		if !ok || p.SID != input.SID || seen[uid] || s.zones[p.SID].ID == 0 {
			return response{code: "invalid_target", status: 400}
		}
		seen[uid] = true
		row := target{UID: uid, SID: p.SID, Result: queued}
		if _, test := s.candidates(row.SID); !test {
			t.Status = pending
		}
		t.Rows = append(t.Rows, row)
	}
	t.Submitter = r.username
	return s.commit(t, "submit", r.username)
}

// review 仅允许待审批任务发生一次审批转换。
func (s *GMTActor) review(r *webRequest) response {
	t, ok := s.tasks[r.id]
	if !ok || t.Status != pending {
		return response{code: "conflict", status: 409}
	}
	if t.Submitter == r.username {
		return response{code: "forbidden", status: 403}
	}
	action := r.decision
	switch action {
	case "approve":
		t.Approved = true
		t.Status = queued
	case "reject":
		t.Status = rejected
	default:
		return response{code: "invalid", status: 400}
	}
	return s.commit(t, action, r.username)
}

// commit 记录审批状态后才允许调度。
func (s *GMTActor) commit(t task, action, operator string) response {
	if err := s.persistTask(t); err != nil {
		return response{code: "save_failed", status: 503}
	}
	s.audit(entry{stamp(), action, t.ID, t.Command, t.Reason, operator})
	return response{data: t}
}

// dispatch 每个节点最多一个在途请求，发出前先保存状态，避免回执丢失时重复执行。
func (s *GMTActor) dispatch(_ tree.Context, _ *dispatch) {
	for _, t := range s.tasks {
		if t.Status != queued {
			continue
		}
		for i, row := range t.Rows {
			if row.Result != queued {
				continue
			}
			keys, test := s.candidates(row.SID)
			if len(keys) == 0 || (!test && !t.Approved) {
				continue
			}
			if len(keys) == 1 {
				s.sendTask(t.ID, i, keys[0])
				continue
			}
			lock := fmt.Sprintf("locate/%d/%d", row.SID, row.UID)
			if s.busy[lock] {
				continue
			}
			s.busy[lock] = true
			s.locate(row, keys, func(key string, _ bool) {
				delete(s.busy, lock)
				if key != "" {
					s.sendTask(t.ID, i, key)
				}
			})
		}
	}
}

// sendTask 定位完成后重新核对审批和节点状态，先落盘再下发。
func (s *GMTActor) sendTask(id string, i int, key string) {
	t := s.tasks[id]
	if t.Status != queued || s.busy[key] || t.Rows[i].Result != queued {
		return
	}
	row := t.Rows[i]
	keys, test := s.candidates(row.SID)
	if !slices.Contains(keys, key) || (!test && !t.Approved) {
		return
	}
	current := t
	current.Rows = slices.Clone(current.Rows)
	current.Rows[i].Result = sending
	if err := s.persistTask(current); err != nil {
		tlog.Error("[gmt/dispatch] 保存下发状态失败, task=%s err=%v", t.ID, err)
		return
	}
	p := s.nodes[key].presence
	line := t.Command
	if row.Expected != nil {
		line += fmt.Sprintf(" %d", *row.Expected)
	}
	cmd := &sspb.GMCommand{Task: t.ID, UID: row.UID, Line: line}
	req := &sspb.GMExecuteReq{Auth: &sspb.GMAuth{}, Server: p.GetServer(), Node: p.GetNode(), Command: cmd}
	s.identity.Sign(req, nil)
	s.busy[key] = true
	err := natsrpc.CallSync(natsrpc.GMTModule(s.project), natsrpc.Game, def.GMT, def.GMT, row.SID, int(p.GetNode()), req, s.self,
		func(_ tree.Context, v any, err error) {
			delete(s.busy, key)
			reply, ok := v.(*sspb.GMExecuteAck)
			if err != nil || !ok || !s.identity.Verify(reply, req.GetAuth().GetSignature()) || reply.GetCode() == "" || reply.GetCode() == "retry" {
				reply = &sspb.GMExecuteAck{Code: uncertain}
			}
			s.finish(cmd, reply)
		})
	if err != nil {
		delete(s.busy, key)
		s.finish(cmd, &sspb.GMExecuteAck{Code: uncertain})
	}
}

// updateStatus 汇总各个目标，未确认的结果不能当作失败重新发放。
func (t *task) updateStatus() {
	t.Status = completed
	for _, row := range t.Rows {
		switch row.Result {
		case queued, sending:
			t.Status = queued
			return
		case uncertain:
			t.Status = uncertain
		case "ok":
		default:
			if t.Status != uncertain {
				t.Status = failed
			}
		}

	}
}

// recoverDispatch 进程重启后无法判断已下发的命令是否执行，保留给运营核实。
func (t *task) recoverDispatch() {
	if t.Status != queued {
		return
	}
	for i, row := range t.Rows {
		if row.Result == sending {
			t.Rows[i].Result = uncertain
		}
	}
	t.updateStatus()
}

// finish 只处理已下发目标的回执。
func (s *GMTActor) finish(cmd *sspb.GMCommand, reply *sspb.GMExecuteAck) {
	t := s.tasks[cmd.GetTask()]
	i := slices.IndexFunc(t.Rows, func(row target) bool { return row.UID == cmd.GetUID() && row.Result == sending })
	if i < 0 {
		return
	}
	t.Rows = slices.Clone(t.Rows)
	t.Rows[i].Result = reply.GetCode()
	t.Rows[i].Output = reply.GetOutput()
	t.updateStatus()
	if err := s.persistTask(t); err != nil {
		t.Rows[i].Result = uncertain
		t.Rows[i].Output = ""
		t.updateStatus()
		s.tasks[t.ID] = t
		tlog.Error("[gmt/finish] 保存回执失败, pid=%v err=%v", cmd.GetUID(), err)
		return
	}
	s.audit(entry{stamp(), "result", t.ID, fmt.Sprintf("UID %d · %s · %s", cmd.GetUID(), reply.GetCode(), reply.GetOutput()), t.Reason, "game"})
}
