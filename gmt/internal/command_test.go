package internal

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gogu-x/gogs/conf"
	gamecmd "github.com/gogu-x/gogs/game/cmd"
	"github.com/gogu-x/gogs/gmt/gm"
	"github.com/gogu-x/gogs/natsrpc"
	"github.com/gogu-x/gogs/pb/sspb"
)

// commandActor 创建无数据库和网络依赖的两区三节点快照。
func commandActor() *GMTActor {
	s := &GMTActor{project: "TEST", identity: natsrpc.GMIdentity{Secret: "test"}, zones: map[int]zone{1: {ID: 1, Test: true}, 2: {ID: 2, Test: true}}, nodes: map[string]node{}}
	catalog, _ := json.Marshal(gamecmd.Commands())
	for _, pair := range [][2]int32{{1, 0}, {1, 1}, {2, 0}} {
		s.heartbeat(&sspb.GMPresenceReq{Server: pair[0], Node: pair[1], Test: true, Environment: conf.Env, CatalogVersion: gm.CatalogVersion, Authority: pair[1] == 0, CommandCatalog: catalog})
	}
	return s
}

// commandRequest 通过与 HTTP 路由相同的预处理解析测试指令。
func commandRequest(t *testing.T, s *GMTActor, payload string) *webRequest {
	t.Helper()
	r := &webRequest{body: []byte(payload), username: "operator"}
	if result := s.verifyTargets(httptest.NewRequest("POST", "/", nil), r); result.code != "" {
		t.Fatal(payload, result)
	}
	return r
}

// TestScopedPlanning 验证写入范围、唯一主节点和冻结目标。
func TestScopedPlanning(t *testing.T) {
	s := commandActor()
	r := commandRequest(t, s, `{"scope":"global","command":"config.reload ItemCfg","reason":"发布"}`)
	plan := s.preview(r).data.(task)
	if plan.Status != pending || len(plan.Rows) != 3 || plan.Rows[0].Node == nil || *plan.Rows[0].Node != 0 {
		t.Fatal(plan)
	}
	r.input.Preview = plan.Preview
	s.zones[3] = zone{ID: 3, Test: true}
	s.heartbeat(&sspb.GMPresenceReq{Server: 3, Node: 1, Test: true, Environment: conf.Env, CatalogVersion: gm.CatalogVersion})
	if got := s.submit(r); got.code != "preview_changed" {
		t.Fatal(got)
	}
	r = commandRequest(t, s, `{"scope":"server","servers":[1,2],"command":"actv.open 10","reason":"补开"}`)
	plan = s.preview(r).data.(task)
	if plan.Status != queued || len(plan.Rows) != 2 || !s.eligible(plan, plan.Rows[0], "1/0", false) {
		t.Fatal(plan)
	}
	s.nodes["1/1"].presence.Authority = true
	if s.preview(r).code != "authority_unavailable" || s.eligible(plan, plan.Rows[0], "1/0", false) {
		t.Fatal("双主仍可执行")
	}
	s.nodes["1/0"].presence.Authority = false
	if s.eligible(plan, plan.Rows[0], "1/0", false) || s.eligible(plan, plan.Rows[0], "1/1", false) {
		t.Fatal("动态变更了主节点")
	}
}

// TestQueryBoundaries 验证查询拒绝写操作，区服和项目级只读查询无需业务服写入。
func TestQueryBoundaries(t *testing.T) {
	s := commandActor()
	write := commandRequest(t, s, `{"scope":"server","servers":[1],"command":"config.reload ItemCfg","reason":"发布"}`)
	if got := s.query(write); got.status != 400 {
		t.Fatal("允许查询接口执行写操作")
	}
	for _, body := range []string{
		`{"scope":"server","servers":[1],"command":"server.info"}`,
		`{"scope":"global","command":"project.info"}`,
	} {
		r := commandRequest(t, s, body)
		plan := s.preview(r).data.(task)
		if len(plan.Rows) != 1 {
			t.Fatal(plan)
		}
		var result task
		s.runQuery(plan, func(v task) { result = v })
		if result.Status != completed || !json.Valid([]byte(result.Rows[0].Output)) {
			t.Fatal(result)
		}
	}
	for _, body := range []string{
		`{"scope":"server","command":"server.online"}`,
		`{"scope":"global","servers":[1],"command":"server.online"}`,
		`{"scope":"global","rows":[{"uid":1,"sid":1}],"command":"server.online"}`,
		`{"scope":"player","command":"config.reload ItemCfg","reason":"test"}`,
	} {
		req := &webRequest{body: []byte(body)}
		if got := s.verifyTargets(httptest.NewRequest("POST", "/", nil), req); got.status != 400 {
			t.Fatal(body, got)
		}
	}
	if got := s.catalog(&webRequest{user: centerUser{Permissions: []string{}}}).data.(map[string]any)["commands"].([]gm.Command); len(got) > 0 {
		t.Fatal(got)
	}
	write.user.Permissions = []string{}
	if got := s.verifyTargets(httptest.NewRequest("POST", "/", nil), write); got.status != 403 {
		t.Fatal("忽略权限列表")
	}
}

// TestOnlinePartial 不以失联节点的历史人数或零值冒充实时回执。
func TestOnlinePartial(t *testing.T) {
	s := commandActor()
	n := s.nodes["1/0"]
	n.seen = time.Now().Add(-time.Minute)
	n.presence.OnlineCount = 9000
	s.nodes["1/0"] = n
	r := commandRequest(t, s, `{"scope":"global","command":"server.online"}`)
	plan := s.preview(r).data.(task)
	if len(plan.Rows) != 3 {
		t.Fatal(plan)
	}
	for i, row := range plan.Rows {
		if row.Result == queued {
			plan.Rows[i].Result = "ok"
			plan.Rows[i].Output = "3"
		}
	}
	plan.summarize()
	if plan.Status != partial || plan.Total == nil || *plan.Total != 6 {
		t.Fatal(plan)
	}
}

// TestTaskResults 检查目标回执与恢复状态的优先级。
func TestTaskResults(t *testing.T) {
	for _, tc := range []struct{ second, want string }{{"ok", completed}, {"invalid", partial}, {uncertain, uncertain}, {sending, queued}} {
		job := task{Status: queued, Rows: []target{{Result: "ok"}, {Result: tc.second}}}
		job.updateStatus()
		if job.Status != tc.want {
			t.Fatal(job)
		}
	}
}

// TestRestrictedSnapshot 验证细分授权同时约束任务回执、查询日志和历史操作记录。
func TestRestrictedSnapshot(t *testing.T) {
	s := commandActor()
	s.tasks = map[string]task{
		"player": {ID: "player", Scope: gm.Player, Command: "player.info", Rows: []target{{Output: "hidden"}}},
		"config": {ID: "config", Scope: gm.Server, Command: "config.reload ItemCfg"},
	}
	s.logs = []entry{
		{Type: "result", Target: "player", Detail: "hidden"},
		{Type: "query", Permission: "player.info", Detail: "hidden"},
		{Type: "query", Permission: "server.online"},
		{Type: "approve", Target: "config"},
		{Type: "maintenance", Target: "1"},
	}
	req := &webRequest{user: centerUser{Permissions: []string{"server.online", "config.reload"}}}
	snap := s.snapshot(req).data.(map[string]any)
	tasks, logs := snap["tasks"].([]task), snap["log"].([]entry)
	if len(tasks) != 1 || tasks[0].ID != "config" || len(logs) != 3 || logs[0].Permission != "server.online" {
		t.Fatalf("权限过滤不符合预期 %+v %+v", tasks, logs)
	}
	full := s.snapshot(&webRequest{}).data.(map[string]any)
	if len(full["tasks"].([]task)) != 2 || len(full["log"].([]entry)) != 5 {
		t.Fatal("旧角色无法查看完整快照")
	}
}

// TestPlayerNodeUnavailable 验证多节点服失联或版本不一致时，玩家查询和修改均不会唤醒另一份角色。
func TestPlayerNodeUnavailable(t *testing.T) {
	s := commandActor()
	job := task{Mode: gm.PerPlayer, Scope: gm.Player, Approved: true}
	row := target{UID: 101, SID: 1}
	n := s.nodes["1/1"]
	for _, read := range []bool{true, false} {
		n.seen = time.Now().Add(-time.Minute)
		s.nodes["1/1"] = n
		if s.eligible(job, row, "1/0", read) {
			t.Fatal("失联时仍允许唤醒玩家")
		}
		n.seen = time.Now()
		n.presence.CatalogVersion = "old"
		s.nodes["1/1"] = n
		if s.eligible(job, row, "1/0", read) {
			t.Fatal("版本不兼容时仍允许唤醒玩家")
		}
		n.presence.CatalogVersion = gm.CatalogVersion
	}
}

// TestPendingRecovery 验证逐条过期中断后仍保留审批限制，并能从全部过期的明细还原任务状态。
func TestPendingRecovery(t *testing.T) {
	job := task{Status: pending, Rows: []target{{Result: expired}, {Result: queued}}}
	job.recoverDispatch()
	if job.Status != pending {
		t.Fatal("恢复后绕过审批", job)
	}
	job.Rows[1].Result = expired
	job.recoverDispatch()
	if job.Status != expired {
		t.Fatal("未根据过期明细恢复任务状态", job)
	}
}

// TestExecutorCatalog 验证新指令只需在执行端注册，未上报的手动指令受写操作约束。
func TestExecutorCatalog(t *testing.T) {
	s := commandActor()
	r := commandRequest(t, s, `{"scope":"global","command":"future.inspect 1","reason":"目录外测试"}`)
	unknown := s.preview(r).data.(task)
	if unknown.ReadOnly || unknown.Status != pending || unknown.Mode != gm.PerNode || len(unknown.Rows) != 3 {
		t.Fatal("目录外指令未按全服写入预览", unknown)
	}
	if got := s.query(r); got.status != 400 {
		t.Fatal("目录外指令不能走只读通道", got)
	}
	r.approver = true
	if got := s.preview(r); got.status != 403 {
		t.Fatal("审批员不应发起目录外指令", got)
	}
	r.approver = false
	r.user.Permissions = []string{"server.info"}
	if got := s.preview(r); got.status != 403 {
		t.Fatal("目录外指令也需要权限", got)
	}
	r.user.Permissions = []string{"future.inspect"}
	cmd := gm.Command{Name: "future.inspect", ReadOnly: true, Mode: gm.PerNode, Scopes: []gm.Scope{gm.Global}}
	report, _ := json.Marshal([]gm.Command{cmd})
	s.nodes["1/1"].presence.CommandCatalog = report
	commands := s.catalog(r).data.(map[string]any)["commands"].([]gm.Command)
	if len(commands) != 1 || commands[0].Name != cmd.Name || !commands[0].ReadOnly {
		t.Fatal("未显示执行端上报的新命令", commands)
	}
	if got := s.query(r); got.async == nil {
		t.Fatal("只读新命令未进入查询通道", got)
	}
	cmd.ReadOnly = false
	report, _ = json.Marshal([]gm.Command{cmd})
	s.nodes["2/0"].presence.CommandCatalog = report
	if got := s.preview(r); got.code != "catalog_mismatch" {
		t.Fatal("同名指令读写属性冲突时仍可执行", got)
	}
}
