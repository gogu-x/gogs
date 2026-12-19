package internal

import (
	"fmt"
	"slices"
	"time"

	"github.com/gogu-x/gogs/gmt/gm"
	"github.com/gogu-x/tree/tlog"
)

// dispatchPending 轮询未完成任务，逐节点限制在途写入，查询不占用写入队列。
func (s *GMTActor) dispatchPending() {
	for _, t := range s.tasks {
		if (t.Status != queued && t.Status != pending) || !t.current() {
			continue
		}
		if t.isExpired() {
			s.expireTask(t)
			continue
		}
		if t.Status != queued {
			continue
		}
		// 已审批任务使用提交时冻结的目标和粒度，不依赖当前展示目录。
		if t.Scope == gm.Global && !t.Approved {
			continue
		}
		for i, row := range t.Rows {
			if row.Result != queued {
				continue
			}
			if t.Mode != gm.PerPlayer {
				s.sendTask(t.ID, i, row.nodeKey())
				continue
			}
			keys, test := s.candidates(row.SID)
			if len(keys) == 0 || !test && !t.Approved {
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

// eligible 确认审批条件仍有效，区服写入不得在主节点发生变化后自动改投。
func (s *GMTActor) eligible(t task, row target, key string, readOnly bool) bool {
	keys, test := s.candidates(row.SID)
	if key == "" || !slices.Contains(keys, key) || !readOnly && !test && !t.Approved || !compatible(s.nodes[key]) {
		return false
	}
	if t.Mode == gm.PerServer && s.authority(keys) != key {
		return false
	}
	if t.Mode != gm.PerPlayer {
		return key == row.nodeKey()
	}
	// 已知多节点区服有节点失联时，不能把剩余节点视为单节点服而唤醒另一份玩家。
	for _, n := range s.nodes {
		if int(n.presence.GetServer()) == row.SID && (time.Since(n.seen) > 12*time.Second || !compatible(n)) {
			return false
		}
	}
	return row.UID != 0
}

// sendTask 落盘执行中标记后才下发，回调按稳定执行编号核对。
func (s *GMTActor) sendTask(id string, i int, key string) {
	t := s.tasks[id]
	if t.Status != queued || t.isExpired() || s.busy[key] || t.Rows[i].Result != queued {
		return
	}
	row := t.Rows[i]
	if !s.eligible(t, row, key, false) {
		return
	}
	nodeID := int(s.nodes[key].presence.GetNode())
	row.Node = &nodeID
	row.Result = sending
	t.Rows = slices.Clone(t.Rows)
	t.Rows[i] = row
	if err := s.persistExecution(t, i); err != nil {
		tlog.Error("[gmt/sendTask] 保存下发状态失败, execution=%s err=%v", row.ExecutionID, err)
		return
	}
	s.busy[key] = true
	s.invoke(t, row, false, func(code, output string) {
		delete(s.busy, key)
		s.finish(id, i, row.ExecutionID, code, output)
	})
}

// finish 只处理与当前目标相符的首次回执，避免回调覆盖已终结状态。
func (s *GMTActor) finish(id string, i int, executionID, code, output string) {
	t := s.tasks[id]
	if i < 0 || i >= len(t.Rows) || t.Rows[i].ExecutionID != executionID || t.Rows[i].Result != sending {
		return
	}
	t.Rows = slices.Clone(t.Rows)
	t.Rows[i].Result, t.Rows[i].Output = code, output
	t.updateStatus()
	if err := s.persistExecution(t, i); err != nil {
		t.Rows[i].Result, t.Rows[i].Output = uncertain, ""
		t.updateStatus()
		s.tasks[id] = t
		tlog.Error("[gmt/finish] 保存回执失败, execution=%v err=%v", executionID, err)
		return
	}
	s.audit(entry{Time: stamp(), Type: "result", Target: id, Detail: fmt.Sprintf("%s · %s · %s", executionID, code, output), Reason: t.Reason, Operator: "game"})
}

// expireTask 未发送的目标独立过期，已发送目标仍等待原有回执。
func (s *GMTActor) expireTask(t task) {
	for i, row := range t.Rows {
		if row.Result != queued {
			continue
		}
		current := s.tasks[t.ID]
		current.Rows = slices.Clone(current.Rows)
		current.Rows[i].Result = expired
		current.updateStatus()
		if err := s.persistExecution(current, i); err != nil {
			tlog.Error("[gmt/expireTask] 保存过期状态失败, execution=%v err=%v", row.ExecutionID, err)
			return
		}
	}
}
