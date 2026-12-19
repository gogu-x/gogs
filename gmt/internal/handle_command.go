package internal

import (
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/gogu-x/gogs/gmt/gm"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// query 仅接收目录中明确标记为只读的指令，直接回执，不创建写入任务。
func (s *GMTActor) query(r *webRequest) response {
	cmd, failure := s.describe(r)
	if failure.code != "" {
		return failure
	}
	if !cmd.ReadOnly {
		return response{code: "invalid", status: 400}
	}
	t, code := s.resolve(r, cmd)
	if code != "" {
		return response{code: code, status: 400}
	}
	if r.input.Preview != "" {
		if _, ok := s.checkPreview(t, r.input.Preview); !ok {
			return response{code: "preview_changed", status: 409}
		}
	}
	t.identify("query-"+bson.NewObjectID().Hex(), 12*time.Second)
	return response{async: func(done func(response)) {
		s.runQuery(t, func(result task) {
			s.audit(entry{Time: stamp(), Type: "query", Target: result.ID, Permission: cmd.Permission,
				Detail: fmt.Sprintf("%s · %s · %d · %s", result.Scope, result.Command, len(result.Rows), result.Status), Reason: result.Reason, Operator: result.Submitter})
			done(response{data: result})
		})
	}}
}

// runQuery 在管理 Actor 上限制查询并发，所有明细返回后统一汇总。
func (s *GMTActor) runQuery(t task, done func(task)) {
	next, active := 0, 0
	pumping := false
	var pump func()
	pump = func() {
		if pumping {
			return
		}
		pumping = true
		for next < len(t.Rows) && active < 64 {
			i := next
			next++
			row := &t.Rows[i]
			if row.Result != queued {
				continue
			}
			if t.isExpired() {
				row.Result = "unavailable"
				continue
			}
			active++
			s.queryTarget(t, row, func(code, output string) {
				row.Result, row.Output = code, output
				active--
				pump()
			})
		}
		pumping = false
		if active == 0 {
			t.summarize()
			done(t)
		}
	}
	pump()
}

// queryTarget 在管理端读取目录信息，在线人数和角色详情必须通过目标 Game 实时获取。
func (s *GMTActor) queryTarget(t task, row *target, done func(string, string)) {
	for _, local := range localQueries {
		if t.Command == local.Name {
			out, _ := json.Marshal(local.run(s, *row))
			done("ok", string(out))
			return
		}
	}
	if t.Mode == gm.PerPlayer {
		s.readPlayer(t, row, func(_ bool, code, output string) { done(code, output) })
		return
	}
	n := s.nodes[row.nodeKey()]
	if !compatible(n) || time.Since(n.seen) > 12*time.Second {
		done("node_unavailable", "")
		return
	}
	s.invoke(t, *row, true, done)
}

// readPlayer 复用玩家定位、版本和心跳检查，归属不明确时禁止唤醒玩家。
func (s *GMTActor) readPlayer(t task, row *target, done func(bool, string, string)) {
	keys, _ := s.candidates(row.SID)
	s.locate(*row, keys, func(key string, online bool) {
		if key == "" || !s.eligible(t, *row, key, true) {
			done(false, "unavailable", "")
			return
		}
		id := int(s.nodes[key].presence.GetNode())
		row.Node = &id
		s.invoke(t, *row, true, func(code, output string) { done(online, code, output) })
	})
}

// summarize 仅统计确认过的会话数，缺失节点通过明细和部分成功状态展示。
func (t *task) summarize() {
	if t.Command == "server.online" {
		var total uint64
		for i, row := range t.Rows {
			if row.Result != "ok" {
				continue
			}
			count, err := strconv.ParseUint(row.Output, 10, 32)
			if err != nil {
				t.Rows[i].Result = "invalid_reply"
				continue
			}
			total += count
			t.Total = &total
		}
	}
	t.updateStatus()
}
