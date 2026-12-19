package actv

import (
	"errors"
	"testing"
	"time"

	"github.com/gogu-x/gogs/conf"
	"github.com/gogu-x/gogs/def"
	templates "github.com/gogu-x/gogs/game/actv/internal/template"
	"github.com/gogu-x/gogs/glconf"
	"github.com/gogu-x/gogs/ipb"
	"github.com/gogu-x/gogs/pb/sspb"
	"github.com/gogu-x/tree"
	"github.com/gogu-x/tree/comm"
	"github.com/gogu-x/tree/db/mongorpc"
)

// openContext 截获单轮活动存盘请求，手动控制回执，不连接数据库。
type openContext struct {
	tree.Context
	req      *tree.Envelope
	save     *mongorpc.UpdateOne
	callback func(tree.Context, any, error)
}

// RequestEnvelope 返回本次活动管理请求。
func (ctx *openContext) RequestEnvelope() *tree.Envelope { return ctx.req }

// Lookup 只提供模拟 Mongo Actor。
func (*openContext) Lookup(name string) (tree.PID, bool) {
	return tree.PID{ID: 1}, name == def.Mongo
}

// RequestCallback 保存存盘参数，由测试决定何时回调。
func (ctx *openContext) RequestCallback(_ tree.PID, msg any, cb func(tree.Context, any, error)) *tree.Envelope {
	ctx.save = msg.(*mongorpc.UpdateOne)
	ctx.callback = cb
	return tree.NewRequest(msg, tree.PID{}, nil, nil)
}

// openForTest 经过实际路由投递区服活动指令。
func openForTest(actor *Actv, id int32, expires int64) *openContext {
	msg := &ipb.GMOpenActv{ConfigID: id, ExpiresAt: expires}
	ctx := &openContext{req: tree.NewRequest(msg, tree.PID{}, nil, nil)}
	actor.HandleMessage(ctx, msg)
	return ctx
}

// assertReply 验证活动回执与持久化结果一致。
func (ctx *openContext) assertReply(t *testing.T, code, output string) {
	t.Helper()
	v, err := ctx.req.AwaitTimeout(time.Second)
	ack, ok := v.(*sspb.GMExecuteAck)
	if err != nil || !ok || ack.Code != code || ack.Output != output {
		t.Fatalf("want %s/%s, got %v err=%v", code, output, v, err)
	}
}

// TestOpenActv 验证只补开当前区服轮次，等待存盘并安全处理失败和重复指令。
func TestOpenActv(t *testing.T) {
	prev, server, rows := conf.GMT, conf.ServerID, glconf.GetAllActvOnlineCfg()
	t.Cleanup(func() {
		conf.GMT, conf.ServerID = prev, server
		if err := glconf.SetActvOnlineCfgForTest(rows); err != nil {
			t.Error(err)
		}
	})
	conf.ServerID = 11
	actor := NewActv()
	actor.registerHandlers()
	templates.Register(actor.actvService)
	store := mongorpc.NewStore(def.Mongo)
	if err := store.Register(newActvPersistenceModel(actor.actvService)); err != nil {
		t.Fatal(err)
	}
	actor.lifecycle = mongorpc.NewLifecycle(store, nil, nil)
	now := time.Unix(comm.NowUnix(), 0).In(time.Local)
	row := func(id int32, start time.Time) *glconf.ActvOnlineCfg {
		return &glconf.ActvOnlineCfg{ID: id, Type: int32(templates.TypeOnline), Available: true,
			TriggerType: 1, TriggerVal: start.Format(time.DateTime), Duration: "1h", ForecastBeforeStart: "1d"}
	}
	active := row(17, now.Add(-48*time.Hour-time.Minute))
	active.Reopen, active.TriggerRept = true, "1d"
	player := row(18, now.Add(-time.Minute))
	player.Type = int32(templates.TypeShop)
	if err := glconf.SetActvOnlineCfgForTest([]*glconf.ActvOnlineCfg{
		active, player, row(19, now.Add(time.Hour)), row(20, now.Add(-2*time.Hour)),
	}); err != nil {
		t.Fatal(err)
	}
	expires := time.Now().Unix() + 60
	conf.GMT.Authority = false
	openForTest(actor, 17, expires).assertReply(t, "not_authority", "")
	conf.GMT.Authority = true
	openForTest(actor, 17, expires).assertReply(t, "not_ready", "")
	actor.ready, actor.serverOpened = true, true
	openForTest(actor, 17, 0).assertReply(t, "expired", "")
	openForTest(actor, 18, expires).assertReply(t, "invalid_activity", "")
	openForTest(actor, 19, expires).assertReply(t, "not_due", "")
	openForTest(actor, 20, expires).assertReply(t, "not_due", "")
	openForTest(actor, 21, expires).assertReply(t, "invalid_activity", "")
	if len(actor.actvService.ListAllActvs()) != 0 {
		t.Fatal("unexpected activity created")
	}

	ctx := openForTest(actor, 17, expires)
	const id = int64(170003)
	meta := actor.actvService.GetActvByID(id).GetMeta()
	if meta == nil || !meta.Started || meta.OwnerID != 11 || !meta.IsDirty() || len(actor.actvService.ListAllActvs()) != 1 {
		t.Fatalf("expected current round only, got %v", meta)
	}
	if ctx.save == nil || ctx.save.Collection != "actv_meta" || ctx.save.Key != id || !ctx.save.Upsert {
		t.Fatalf("save=%v", ctx.save)
	}
	if _, err := ctx.req.AwaitTimeout(time.Millisecond); !errors.Is(err, tree.ErrTimeout) {
		t.Fatal("acknowledged before persistence")
	}
	revision := meta.Revision()
	ctx.callback(ctx, nil, errors.New("storage unavailable"))
	ctx.assertReply(t, "retry", "")
	if !meta.IsDirty() {
		t.Fatal("failed save dropped state")
	}
	ctx = openForTest(actor, 17, expires)
	ctx.callback(ctx, nil, nil)
	ctx.assertReply(t, "ok", "170003")
	ctx = openForTest(actor, 17, expires)
	ctx.assertReply(t, "ok", "170003")
	if meta.Revision() != revision || meta.IsDirty() || ctx.save != nil || len(actor.actvService.ListAllActvs()) != 1 {
		t.Fatal("replay modified existing activity")
	}
	actor.actvService.EndActv(id)
	openForTest(actor, 17, expires).assertReply(t, "conflict", "")
}
