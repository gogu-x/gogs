package internal

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gogu-x/gogs/conf"
	"github.com/gogu-x/gogs/def"
	gamecmd "github.com/gogu-x/gogs/game/cmd"
	"github.com/gogu-x/gogs/ipb"
	"github.com/gogu-x/gogs/natsrpc"
	_ "github.com/gogu-x/gogs/pb"
	"github.com/gogu-x/gogs/pb/sspb"
	"github.com/gogu-x/tree"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"sync/atomic"
)

// TestGMTWebBoundary 公开项目编号，业务接口仍需凭证，源码不可下载。
func TestGMTWebBoundary(t *testing.T) {
	handler := (&GMTActor{project: "G1"}).router()
	for path, status := range map[string]int{"/api/v1/gmt/project": 200, "/api/v1/gmt/snapshot": 401, "/src/main.tsx": 404, "/.env": 404, "/healthz": 200} {
		req := httptest.NewRequest("GET", path, nil)
		req.Header.Set("X-Project-ID", "G1")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != status {
			t.Fatalf("%s: %d", path, w.Code)
		}
		if path == "/api/v1/gmt/project" && strings.TrimSpace(w.Body.String()) != `{"id":"G1"}` {
			t.Fatal("unexpected project metadata")
		}
	}
}

// TestProjectBoundary 同一凭证也不能访问部署范围外的项目。
func TestProjectBoundary(t *testing.T) {
	s := &GMTActor{project: "G1"}
	req := httptest.NewRequest("GET", "/api/v1/gmt/snapshot", nil)
	req.Header.Set("Authorization", "Bearer operator")
	req.Header.Set("X-Project-ID", "G2")
	w := httptest.NewRecorder()
	s.router().ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Fatal(w.Code)
	}
}

// TestNodeRoute 验证角色归属、区服隔离和过期节点。
func TestNodeRoute(t *testing.T) {
	s := &GMTActor{nodes: map[string]node{}, zones: map[int]zone{1: {ID: 1, Open: true, Test: true}}}
	s.heartbeat(&sspb.GMPresenceReq{Server: 2, Node: 3})
	if keys, _ := s.candidates(1); len(keys) != 0 {
		t.Fatal("wrong zone")
	}
	s.heartbeat(&sspb.GMPresenceReq{Server: 1, Node: 1, Test: true})
	s.heartbeat(&sspb.GMPresenceReq{Server: 1, Node: 2})
	if keys, test := s.candidates(1); len(keys) != 2 || test {
		t.Fatal("mixed zone")
	}
	n := s.nodes["1/2"]
	n.seen = time.Now().Add(-13 * time.Second)
	s.nodes["1/2"] = n
	if keys, test := s.candidates(1); len(keys) != 1 || !test {
		t.Fatal("expired node")
	}
}

// TestGMTIntegration 仅在专用临时服务上运行跨服回归，不使用业务配置。
func TestGMTIntegration(t *testing.T) {
	if os.Getenv("GMT_ISOLATED_TEST") != "1" {
		t.Skip("需要临时 MongoDB 和 NATS")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	client, err := mongo.Connect(options.Client().ApplyURI("mongodb://127.0.0.1:37117/?directConnection=true"))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Disconnect(ctx)
	key := strings.Repeat("x", 32)

	db := &storage{gmt: client.Database("gmt_test")}
	var lookups atomic.Int32
	var synced atomic.Int32
	platform := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/sso/verify" {
			auth := r.Header.Get("Authorization")
			if auth != "Bearer operator" && auth != "Bearer approver" {
				w.WriteHeader(401)
				return
			}
			json.NewEncoder(w).Encode(centerReply{User: centerUser{Username: auth[7:], Approver: auth == "Bearer approver"}})
			return
		}
		if r.URL.Path == "/api/v1/project/handshake" {
			var input struct{ Scope string }
			if json.NewDecoder(r.Body).Decode(&input) != nil || input.Scope != "gmt" {
				http.Error(w, "invalid", 403)
				return
			}
			io.WriteString(w, `{"token":"test","expires_in":3600}`)
			return
		}
		if r.Header.Get("Authorization") != "Bearer test" {
			http.Error(w, "invalid", 403)
			return
		}
		if r.URL.Path == "/api/v1/gmt/servers" {
			if r.Method == "GET" {
				t.Error("unexpected directory import")
				return
			}
			var z zone
			_ = json.NewDecoder(r.Body).Decode(&z)
			if z.ID == 1 && !z.Open {
				synced.Store(1)
			}
			io.WriteString(w, `{"ok":true}`)
			return
		}
		if r.URL.Path != "/api/v1/gmt/lookup" {
			http.NotFound(w, r)
			return
		}
		lookups.Add(1)
		var q accountQuery
		_ = json.NewDecoder(r.Body).Decode(&q)
		var rows []role
		for _, uid := range q.UIDs {
			if uid == 103 {
				rows = append(rows, role{UID: uid, SID: 1, Account: "conflict"})
			}
			if uid == 101 || uid == 102 {
				rows = append(rows, role{UID: uid, SID: int(uid - 100), Account: "acct"})
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"accounts": rows})
	}))
	defer platform.Close()
	old := conf.PlatformHTTPURL
	conf.PlatformHTTPURL = platform.URL
	defer func() { conf.PlatformHTTPURL = old }()
	cfg := conf.GMTConfig{
		Project: "TEST", Addr: "127.0.0.1:0",
		Secret: key,
	}
	s, err := New(ctx, cfg, db.gmt)
	if err != nil {
		t.Fatal(err)
	}
	tree.Spawn(natsrpc.NewNats(natsrpc.GMTModule("TEST"), 0, 0, testURL), s)
	defer tree.Shutdown()
	url := "http://" + s.listener.Addr().String()
	resp, err := http.Get(url + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatal(resp.StatusCode)
	}

	call := func(path, token, body string, status int) string {
		t.Helper()
		method := "POST"
		if body == "" {
			method = "GET"
		} else if strings.HasPrefix(path, "servers/") {
			method = "PUT"
		}
		req, err := http.NewRequestWithContext(ctx, method, url+"/api/v1/gmt/"+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("X-Project-ID", "TEST")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		data, err := io.ReadAll(resp.Body)
		if err != nil || resp.StatusCode != status {
			t.Fatalf("%s status=%d body=%s err=%v", path, resp.StatusCode, data, err)
		}
		return string(data)
	}
	call("snapshot", "bad", "", 401)
	snapshot := call("snapshot", "operator", "", 200)
	if strings.Contains(snapshot, `"players"`) || lookups.Load() != 0 {
		t.Fatal("unexpected account list")
	}
	call("servers", "operator", `{"id":1,"name":"One","endpoint":"game1","open":true,"reason":"test"}`, 200)
	call("servers", "operator", `{"id":2,"name":"Two","endpoint":"game2","test":true,"open":true,"reason":"test"}`, 200)
	for _, id := range []int{1, 2, 3} {
		nodeCtx, stop := context.WithCancel(ctx)
		child := exec.CommandContext(nodeCtx, os.Args[0], "-test.run=^TestGameNode$")
		child.Env = append(os.Environ(), "GMT_NODE_TEST="+strconv.Itoa(id))
		child.Stdout = os.Stdout
		child.Stderr = os.Stderr
		if err := child.Start(); err != nil {
			stop()
			t.Fatal(err)
		}
		defer func() { stop(); _ = child.Wait() }()
	}
	type view struct {
		Servers []zone

		Tasks []task
	}
	wait := func(ready func(view) bool) {
		t.Helper()
		for {
			var snapshot view
			if err := json.Unmarshal([]byte(call("snapshot", "operator", "", 200)), &snapshot); err != nil {
				t.Fatal(err)
			}
			if ready(snapshot) {
				return
			}
			if ctx.Err() != nil {
				t.Fatalf("timeout: %+v", snapshot)
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
	wait(func(v view) bool {
		return len(v.Servers) == 2 && v.Servers[0].Nodes == 2 && v.Servers[1].Nodes == 1 && v.Servers[0].Online == 1
	})
	call("lookup", "operator", `{}`, 400)
	if lookups.Load() != 0 {
		t.Fatal("empty query reached platform")
	}
	var rows []role
	if err := json.Unmarshal([]byte(call("lookup", "approver", `{"uids":[101]}`, 200)), &rows); err != nil || len(rows) != 1 || rows[0].Name != "hero" || rows[0].Level != 3 || !rows[0].Online {
		t.Fatal("role lookup failed", rows, err)
	}
	if err := json.Unmarshal([]byte(call("lookup", "operator", `{"uids":[103]}`, 200)), &rows); err != nil || len(rows) != 1 || rows[0].Available || rows[0].Online {
		t.Fatal("ambiguous owner accepted", rows, err)
	}
	call("tasks", "operator", `{"rows":[{"uid":101,"sid":2}],"command":"player.info","reason":"stale"}`, 400)
	var task1 task
	if err := json.Unmarshal([]byte(call("tasks", "operator", `{"rows":[{"uid":101,"sid":1},{"uid":102,"sid":2}],"command":"player.info","reason":"test"}`, 200)), &task1); err != nil || task1.Status != pending {
		t.Fatal("approval missing", err)
	}
	path := "tasks/" + task1.ID + "/approve"
	call(path, "operator", "{}", 403)
	call(path, "approver", "{}", 200)
	call(path, "approver", "{}", 409)
	tree.Send(s.self, &dispatch{})
	wait(func(v view) bool {
		return len(v.Tasks) == 1 && v.Tasks[0].Status == completed && v.Tasks[0].Rows[0].Output == "101" && v.Tasks[0].Rows[1].Output == "102"
	})
	call("servers/1", "operator", `{"id":1,"name":"One","endpoint":"game1","version":1,"open":false,"reason":"test"}`, 200)
	wait(func(v view) bool {
		return synced.Load() == 1 && !v.Servers[0].Pending && !v.Servers[0].Open && v.Servers[0].Online == 0 && v.Servers[0].Nodes == 2
	})
	restarted := &GMTActor{store: db, zones: map[int]zone{}, tasks: map[string]task{}}
	if err := restarted.load(ctx); err != nil || restarted.tasks[task1.ID].Status != completed || restarted.zones[1].Open || restarted.zones[1].Pending || len(restarted.logs) == 0 {
		t.Fatal("restart failed", err)
	}
	call("snapshot", "operator", "", http.StatusOK)
}

const testURL = "nats://127.0.0.1:34222"

// TestGameNode 在独立进程中运行游戏服真实的命令入口及 RPC，只替换玩家网关。
func TestGameNode(t *testing.T) {
	id, err := strconv.Atoi(os.Getenv("GMT_NODE_TEST"))
	if err != nil || os.Getenv("GMT_ISOLATED_TEST") != "1" {
		t.Skip("仅供联测子进程使用")
	}
	conf.PlatformProjectID = "TEST"
	conf.GMT.Secret = strings.Repeat("x", 32)
	conf.ServerID = id
	conf.NodeId = 1
	if id == 3 {
		conf.ServerID = 1
		conf.NodeId = 2
	}
	conf.GameIsTest = id == 2
	tree.Spawn(natsrpc.NewNats(natsrpc.Game, conf.ServerID, conf.NodeId, testURL), &testGate{online: true}, gamecmd.New())
	defer tree.Shutdown()
	time.Sleep(25 * time.Second)
}

type testGate struct{ online bool }

// Name 提供测试网关名称。
func (*testGate) Name() string { return def.GameGate }

// OnInit 无需初始化玩家库。
func (*testGate) OnInit(tree.Context) {}

// OnStop 无需存盘。
func (*testGate) OnStop(tree.Context) {}

// HandleMessage 校验投递目标，模拟玩家存盘以及维护断线。
func (g *testGate) HandleMessage(ctx tree.Context, msg any) {
	uid := uint64(conf.ServerID + 100)
	if query, ok := msg.(*ipb.GMOnline); ok {
		owner := conf.NodeId == 1 && query.UID == uid
		state := &ipb.GMOnline{Resident: owner || query.UID == 103, Online: g.online && owner}
		if conf.NodeId == 2 {
			ctx.Response(state, nil)
			return
		}
		if g.online {
			state.Count = 1
		}
		ctx.Response(state, nil)
		return
	}
	if state, ok := msg.(*ipb.GMState); ok {
		g.online = state.Open
		return
	}
	if conf.NodeId == 2 {
		panic("wrong node")
	}
	delivery := msg.(*ipb.DeliverToPlayer)
	if delivery.GetUID() == 103 {
		panic("ambiguous delivery")
	}
	cmd := delivery.GetPayload().(*sspb.GMCommand)
	if cmd.GetUID() != uid || delivery.GetUID() != uid || cmd.GetLine() != "player.info" {
		ctx.Response(&sspb.GMExecuteAck{Code: "invalid"}, nil)
		return
	}
	output := strconv.FormatUint(uid, 10)
	if strings.HasPrefix(cmd.GetTask(), "lookup-") {
		output = `{"name":"hero","level":3,"uid":` + output + "}"
	}
	ctx.Response(&sspb.GMExecuteAck{Code: "ok", Output: output}, nil)
}

// TestRecoverDispatch 模拟派发后中断，已发目标不能再次进入队列。
func TestRecoverDispatch(t *testing.T) {
	job := task{Status: queued, Rows: []target{{Result: sending}, {Result: queued}, {Result: "ok"}}}
	job.recoverDispatch()
	if job.Status != queued || job.Rows[0].Result != uncertain || job.Rows[1].Result != queued || job.Rows[2].Result != "ok" {
		t.Fatal(job)
	}
	job.Rows[1].Result = "ok"
	job.updateStatus()
	if job.Status != uncertain {
		t.Fatal(job.Status)
	}
}
