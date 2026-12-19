package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gogu-x/gogs/conf"
	"github.com/gogu-x/gogs/def"
	"github.com/gogu-x/gogs/game/play"
	"github.com/gogu-x/gogs/gmt/gm"
	"github.com/gogu-x/gogs/ipb"
	"github.com/gogu-x/gogs/natsrpc"
	"github.com/gogu-x/gogs/pb/sspb"
	"github.com/gogu-x/tree"
	"google.golang.org/protobuf/proto"
)

// testGM 设置隔离的本机身份，禁用真实网络心跳。
func testGM(t *testing.T) *GMActor {
	t.Helper()
	prev, env, sid, node := conf.GMT, conf.Env, conf.ServerID, conf.NodeId
	t.Cleanup(func() { conf.GMT, conf.Env, conf.ServerID, conf.NodeId = prev, env, sid, node })
	conf.GMT, conf.Env, conf.ServerID, conf.NodeId = conf.GMTConfig{}, "test", 3, 0
	a := New()
	a.identity = natsrpc.GMIdentity{Project: "GAME", Secret: strings.Repeat("x", 32)}
	a.register()
	a.writes = make(map[string]*writeResult)
	a.reloads = make(chan reloadRequest, 4)
	return a
}

// testCommand 构造目标与本机一致的新协议指令。
func testCommand(line string, scope gm.Scope, mode gm.ExecuteMode, uid uint64) *sspb.GMCommand {
	return &sspb.GMCommand{
		Task: "op", UID: uid, Line: line, Scope: string(scope), ExecutionId: gm.ExecutionID("op", mode, conf.ServerID, conf.NodeId, uid),
		Environment: conf.Env, CatalogVersion: gm.CatalogVersion, ExpiresAt: time.Now().Unix() + 60, RequireAuthority: mode == gm.PerServer,
	}
}

// TestCommandTarget 验证新协议必须具备完整目标，旧协议仅保留明确 UID 的玩家路径。
func TestCommandTarget(t *testing.T) {
	testGM(t)
	now := time.Now().Unix()
	check := func(cmd *sspb.GMCommand, want string) {
		t.Helper()
		_, _, code := validateCommand(cmd, now)
		if code != want {
			t.Fatalf("%v: got %q want %q", cmd, code, want)
		}
	}
	check(nil, "invalid")
	legacy := &sspb.GMCommand{Task: "op", Line: "player.info", UID: 5}
	check(legacy, "")
	legacy.UID = 0
	check(legacy, "invalid_target")
	legacy.UID = 5
	legacy.Line = "server.online"
	check(legacy, "invalid_scope")
	check(testCommand("asset.adjust 1 3", gm.Player, gm.PerPlayer, 5), "")
	check(testCommand("asset.adjust bad 3", gm.Player, gm.PerPlayer, 5), "")
	check(testCommand("asset.adjust 1 3", gm.Server, gm.PerPlayer, 5), "invalid_scope")
	cmd := testCommand("actv.open 33", gm.Server, gm.PerServer, 0)
	check(cmd, "not_authority")
	conf.GMT.Authority = true
	check(cmd, "")
	cmd.RequireAuthority = false
	check(cmd, "not_authority")
	cmd = testCommand("server.online", gm.Global, gm.PerNode, 0)
	check(cmd, "")
	cmd.RequireAuthority = true
	check(cmd, "not_authority")
	cmd.RequireAuthority = false
	cmd.UID = 42
	check(cmd, "invalid_target")
	cmd.UID = 0
	cmd.ExecutionId = gm.ExecutionID(cmd.Task, gm.PerNode, 3, 1, 0)
	check(cmd, "invalid_target")
	cmd.ExpiresAt = now
	check(cmd, "expired")
	cmd.CatalogVersion = "wrong"
	check(cmd, "catalog_mismatch")
	cmd.Environment = "prod"
	check(cmd, "environment_mismatch")
	cmd.Scope = ""
	cmd.UID = 42
	cmd.Line = "player.info"
	check(cmd, "invalid_target")
}

// TestCommands 检查上报目录与实际处理方法一一对应，外部修改不会改变本机注册。
func TestCommands(t *testing.T) {
	commands := Commands()
	players := play.GMCommands()
	if len(commands) != len(players)+3 || !reflect.DeepEqual(commands[:len(players)], players) {
		t.Fatalf("unexpected game commands: %v", commands)
	}
	seen := map[string]bool{}
	for i, route := range gameRoutes {
		if route.handle == nil || route.Name == "" || seen[route.Name] || !reflect.DeepEqual(route.Command, commands[i]) {
			t.Fatalf("invalid registration: %v", route.Command)
		}
		seen[route.Name] = true
		commands[i].Name = "unknown"
		commands[i].Scopes[0] = ""
		if len(commands[i].Params) > 0 {
			commands[i].Params[0].Type = ""
		}
	}
	for _, name := range []string{"server.online", "config.reload", "actv.open"} {
		if !seen[name] {
			t.Fatal("missing command", name)
		}
	}
	for _, spec := range Commands() {
		if !seen[spec.Name] || spec.Scopes[0] == "" || len(spec.Params) > 0 && spec.Params[0].Type == "" {
			t.Fatalf("exposed internal descriptor: %v", spec)
		}
	}
}

// TestCommandRestrictions 验证本机拒绝未注册指令、只读请求中的写操作及违规业务参数。
func TestCommandRestrictions(t *testing.T) {
	a := testGM(t)
	conf.GMT.Authority = true
	for _, cmd := range []*sspb.GMCommand{
		testCommand("asset.adjust 1 3", gm.Player, gm.PerPlayer, 5),
		{Task: "legacy", Line: "asset.adjust 1 3", UID: 5},
		testCommand("config.reload ItemCfg", gm.Global, gm.PerNode, 0),
		testCommand("actv.open 1", gm.Server, gm.PerServer, 0),
	} {
		cmd.ReadOnly = true
		var got string
		a.dispatch(nil, cmd, func(code, _ string) { got = code })
		if got != "forbidden" || len(a.writes) != 0 {
			t.Fatalf("read-only write %v returned %q", cmd, got)
		}
	}
	check := func(cmd *sspb.GMCommand, want string) {
		t.Helper()
		var got string
		a.dispatch(nil, cmd, func(code, _ string) { got = code })
		if got != want || len(a.reloads) != 0 {
			t.Fatalf("%v: got %q want %q", cmd, got, want)
		}
	}
	check(testCommand("unknown", gm.Player, gm.PerPlayer, 5), "unsupported_command")
	check(testCommand("server.info", gm.Server, gm.PerServer, 0), "unsupported_command")
	check(testCommand("project.info", gm.Global, gm.Once, 0), "unsupported_command")
	check(testCommand("config.reload TaskCfg", gm.Global, gm.PerNode, 0), "invalid_table")
	check(testCommand("actv.open 0", gm.Server, gm.PerServer, 0), "invalid")
}

type commandContext struct {
	tree.Context
	req     *tree.Envelope
	actor   string
	payload any
	result  any
}

// Self 使用未注册的 PID，避免测试期间发起网络心跳。
func (*commandContext) Self() tree.PID { return tree.PID{} }

// TestPresenceCatalog 验证启动时生成的目录与本机注册一致，修改后无法通过验签。
func TestPresenceCatalog(t *testing.T) {
	prev, project := conf.GMT, conf.PlatformProjectID
	t.Cleanup(func() { conf.GMT, conf.PlatformProjectID = prev, project })
	conf.GMT.Secret, conf.PlatformProjectID = strings.Repeat("x", 32), "GAME"
	a := New()
	a.OnInit(&commandContext{})
	defer a.OnStop(nil)
	p := a.presence(7)
	var commands []gm.Command
	if !a.identity.Verify(p, nil) || json.Unmarshal(p.CommandCatalog, &commands) != nil || !reflect.DeepEqual(commands, Commands()) {
		t.Fatalf("invalid heartbeat commands %v", commands)
	}
	p.CommandCatalog = []byte("[]")
	if a.identity.Verify(p, nil) {
		t.Fatal("tampered catalog accepted")
	}
}

// RequestEnvelope 返回等待签名回执的本地请求。
func (ctx *commandContext) RequestEnvelope() *tree.Envelope { return ctx.req }

// Lookup 记录路由选择的业务 Actor 名称。
func (ctx *commandContext) Lookup(name string) (tree.PID, bool) {
	ctx.actor = name
	return tree.PID{ID: 1}, true
}

// RequestCallback 直接提供指定业务回执，不依赖运行中的网关或活动服务。
func (ctx *commandContext) RequestCallback(_ tree.PID, msg any, cb func(tree.Context, any, error)) *tree.Envelope {
	ctx.payload = msg
	cb(ctx, ctx.result, nil)
	return tree.NewRequest(msg, tree.PID{}, nil, nil)
}

// TestSignedDispatch 验证路由、实时人数、签名关联和错误目标隔离。
func TestSignedDispatch(t *testing.T) {
	a := testGM(t)
	send := func(cmd *sspb.GMCommand, result any, output string) *commandContext {
		t.Helper()
		msg := &sspb.GMExecuteReq{Auth: &sspb.GMAuth{}, Server: 3, Command: cmd}
		a.identity.Sign(msg, nil)
		ctx := &commandContext{req: tree.NewRequest(msg, tree.PID{}, nil, nil), result: result}
		a.HandleMessage(ctx, msg)
		v, err := ctx.req.AwaitTimeout(time.Second)
		ack, ok := v.(*sspb.GMExecuteAck)
		if err != nil || !ok || ack.Code != "ok" || ack.Output != output || !a.identity.Verify(ack, msg.Auth.Signature) {
			t.Fatalf("unexpected reply %v err=%v", v, err)
		}
		return ctx
	}
	cmd := testCommand("server.online", gm.Server, gm.PerNode, 0)
	cmd.ReadOnly = true
	for _, count := range []uint32{3, 0} {
		want := "3"
		if count == 0 {
			want = "0"
		}
		ctx := send(cmd, &ipb.GMOnline{Count: count}, want)
		if query, ok := ctx.payload.(*ipb.GMOnline); !ok || query.UID != 0 || ctx.actor != def.GameGate {
			t.Fatalf("online route %s %v", ctx.actor, ctx.payload)
		}
	}
	cmd = testCommand("player.info", gm.Player, gm.PerPlayer, 12)
	cmd.ReadOnly = true
	ctx := send(cmd, &sspb.GMExecuteAck{Code: "ok", Output: "player"}, "player")
	if deliver, ok := ctx.payload.(*ipb.DeliverToPlayer); !ok || deliver.UID != 12 || deliver.Payload != cmd || ctx.actor != def.GameGate {
		t.Fatalf("player route %s %v", ctx.actor, ctx.payload)
	}
	conf.GMT.Authority = true
	cmd = testCommand("actv.open 3", gm.Global, gm.PerServer, 0)
	ctx = send(cmd, &sspb.GMExecuteAck{Code: "ok", Output: "30001"}, "30001")
	if open, ok := ctx.payload.(*ipb.GMOpenActv); !ok || open.ConfigID != 3 || open.ExpiresAt != cmd.ExpiresAt || ctx.actor != def.ActorActv {
		t.Fatalf("activity route %s %v", ctx.actor, ctx.payload)
	}
	msg := &sspb.GMExecuteReq{Auth: &sspb.GMAuth{}, Server: 3, Node: 1, Command: testCommand("server.online", gm.Server, gm.PerNode, 0)}
	a.identity.Sign(msg, nil)
	ctx = &commandContext{req: tree.NewRequest(msg, tree.PID{}, nil, nil)}
	a.HandleMessage(ctx, msg)
	msg.Node = 0
	a.HandleMessage(ctx, msg)
	if ctx.actor != "" {
		t.Fatal("wrong target or invalid signature reached actor")
	}
}

// TestReloadReplay 验证同一执行编号的并发和已完成请求只加载一次，参数变化拒绝。
func TestReloadReplay(t *testing.T) {
	a := testGM(t)
	cmd := testCommand("config.reload ItemCfg", gm.Server, gm.PerNode, 0)
	var codes []string
	reply := func(code, output string) { codes = append(codes, code+"/"+output) }
	a.dispatch(nil, cmd, reply)
	dup := proto.Clone(cmd).(*sspb.GMCommand)
	a.dispatch(nil, dup, reply)
	dup.Line = "config.reload EquipmentSlotCfg"
	a.dispatch(nil, dup, reply)
	if len(a.reloads) != 1 || !slices.Equal(codes, []string{"conflict/"}) {
		t.Fatalf("pending loads=%d result=%v", len(a.reloads), codes)
	}
	job := <-a.reloads
	job.reply("ok", job.table)
	a.dispatch(nil, cmd, reply)
	if len(a.reloads) != 0 || !slices.Equal(codes, []string{"conflict/", "ok/ItemCfg", "ok/ItemCfg", "ok/ItemCfg"}) {
		t.Fatalf("repeated loads=%d result=%v", len(a.reloads), codes)
	}
}

// TestReloadQueue 验证异步重载按入队顺序回执，过期请求不再加载，失败不自动重试。
func TestReloadQueue(t *testing.T) {
	a := testGM(t)
	pid := tree.SpawnOne(New())
	defer tree.Stop(pid)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	results := make(chan string, 3)
	reply := func(code, name string) { results <- code + "/" + name }
	expires := time.Now().Unix() + 60
	a.reloads <- reloadRequest{"BattleEquipCfg", 0, reply}
	a.reloads <- reloadRequest{"ItemCfg", expires, reply}
	a.reloads <- reloadRequest{"EquipmentSlotCfg", expires, reply}
	var loaded []string
	go runReloads(ctx, pid, a.reloads, func(name string) error {
		loaded = append(loaded, name)
		if name == "ItemCfg" {
			return errors.New("unavailable")
		}
		return nil
	})
	for _, want := range []string{"expired/BattleEquipCfg", "reload_failed/ItemCfg", "ok/EquipmentSlotCfg"} {
		select {
		case got := <-results:
			if got != want {
				t.Fatalf("got %s want %s", got, want)
			}
		case <-time.After(time.Second):
			t.Fatalf("missing %s", want)
		}
	}
	if !slices.Equal(loaded, []string{"ItemCfg", "EquipmentSlotCfg"}) {
		t.Fatalf("loaded=%v", loaded)
	}
}
