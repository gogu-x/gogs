package itest

import (
	"testing"

	"github.com/gogu-x/gogs/def"
	playinternal "github.com/gogu-x/gogs/game/play/internal"
	"github.com/gogu-x/gogs/game/play/internal/core"
	"github.com/gogu-x/gogs/game/play/internal/logic"
	"github.com/gogu-x/gogs/game/play/internal/player"
	"github.com/gogu-x/gogs/glconf"
	"github.com/gogu-x/gogs/ipb"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_cultivation"
	"github.com/gogu-x/gogs/pb/cspb/pb_task"
	"github.com/gogu-x/tree"
	"github.com/gogu-x/tree/comm"
	"go.mongodb.org/mongo-driver/v2/bson"
	"google.golang.org/protobuf/proto"
)

// testPillID 是测试使用的丹药资源编号。
const testPillID = 3007

// installCultivationConfig 安装修炼规则、两个境界和一种丹药，并在测试结束时恢复原配置。
func installCultivationConfig(t *testing.T) {
	t.Helper()
	rules, realms, pills := glconf.GetAllCultivationRuleCfg(), glconf.GetAllCultivationRealmCfg(), glconf.GetAllCultivationPillCfg()
	t.Cleanup(func() {
		_ = glconf.SetCultivationRuleCfgForTest(rules)
		_ = glconf.SetCultivationRealmCfgForTest(realms)
		_ = glconf.SetCultivationPillCfgForTest(pills)
	})
	steps := []error{
		glconf.SetCultivationRuleCfgForTest([]*glconf.CultivationRuleCfg{{CfgID: 1, InitialRealm: 2, OfflineSeconds: 60}}),
		glconf.SetCultivationRealmCfgForTest([]*glconf.CultivationRealmCfg{{CfgID: 2, NextID: 5, Required: 600, PerMinute: 10}, {CfgID: 5}}),
		glconf.SetCultivationPillCfgForTest([]*glconf.CultivationPillCfg{{CfgID: testPillID, Gain: 600}}),
	}
	for _, err := range steps {
		if err != nil {
			t.Fatal(err)
		}
	}
}

// playerHarness 启动绑定测试会话的玩家 Actor，并提供推进时间和收发消息的辅助方法。
type playerHarness struct {
	t      *testing.T         // 当前测试。
	agent  *recorderActor     // 记录推送消息的会话代理。
	pid    tree.PID           // 玩家 Actor 进程编号。
	offset int64              // 当前服务器时间偏移秒数。
	data   *player.Player     // 玩家内存数据。
	tasks  []*pb_task.TaskNtf // 按收到顺序记录的单任务变化通知。
}

// newPlayerHarness 用指定玩家数据启动注册了全部路由和事件的玩家 Actor，测试结束时恢复时间偏移并停止 Actor。
func newPlayerHarness(t *testing.T, data *player.Player) *playerHarness {
	t.Helper()
	agent := newRecorder(def.SessionAgentName(testUID))
	spawnRecorder(t, agent)
	original, err := comm.SetTimeOffset(0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = comm.SetTimeOffset(original) })
	boot := func(actor *core.PlayerActor) {
		playinternal.InitEvent(actor)
		playinternal.InitRoutes(actor)
	}
	pid := tree.SpawnOne(&core.PlayerActor{UID: testUID, Player: data, Boot: boot})
	t.Cleanup(func() { tree.Stop(pid) })
	tree.Send(pid, &ipb.PlayerSessionOpened{UID: testUID, Generation: 1})
	return &playerHarness{t: t, agent: agent, pid: pid, offset: original, data: data}
}

// advance 把服务器时间向后推进指定秒数。
func (h *playerHarness) advance(seconds int64) {
	h.t.Helper()
	h.offset += seconds
	if _, err := comm.SetTimeOffset(h.offset); err != nil {
		h.t.Fatal(err)
	}
}

// next 返回下一条推送的非任务通知协议消息，途中收到的任务变化通知记录到 tasks。
func (h *playerHarness) next() interface{} {
	h.t.Helper()
	for {
		msg := receive[*ipb.PushToMsg](h.t, h.agent).Msg
		if ntf, ok := msg.(*pb_task.TaskNtf); ok {
			h.tasks = append(h.tasks, ntf)
			continue
		}
		return msg
	}
}

// send 发送客户端请求并返回下一条推送的非任务通知协议消息。
func (h *playerHarness) send(req proto.Message) interface{} {
	h.t.Helper()
	tree.Send(h.pid, &ipb.PlayerInbound{UID: testUID, Generation: 1, Message: req})
	return h.next()
}

// expectAsset 读取下一条资源变化推送并校验只包含指定资源的最新余额。
func (h *playerHarness) expectAsset(id uint64, count int64) {
	h.t.Helper()
	assets := h.next().(*pb_common.AssetsNtf).GetAssets()
	if len(assets) != 1 || assets[0].GetId() != id || assets[0].GetCount() != count {
		h.t.Fatalf("资源变化推送错误: %v", assets)
	}
}

// TestCultivation 验证离线修为封顶、服丹、连续突破和存档往返，丹药读写公共资源并推送变化，失败只返回错误码。
func TestCultivation(t *testing.T) {
	installCultivationConfig(t)
	data := logic.NewPlayerData(testUID)
	data.GetAssetMgr().Add(testPillID, 2)
	data.GetAssetMgr().PackChanges()
	h := newPlayerHarness(t, data)

	if ack := h.send(&pb.GetCultivationReq{UID: testUID, RequestId: 1}).(*pb.GetCultivationAck); ack.GetCode() != pb_common.ErrCode_OK || ack.GetData().GetRealmId() != 2 {
		t.Fatal(ack)
	}
	if ack := h.send(&pb.CultivationBreakthroughReq{UID: testUID, RequestId: 2}).(*pb.CultivationBreakthroughAck); ack.GetCode() != pb_common.ErrCode_INVALID_ITEM_STATE || ack.GetData() != nil {
		t.Fatalf("修为未满突破应只返回错误码: %v", ack)
	}
	h.advance(12 * 3600)
	if ack := h.send(&pb.GetCultivationReq{UID: testUID, RequestId: 3}).(*pb.GetCultivationAck); ack.GetData().GetProgress() > 11 || ack.GetData().GetProgress() < 10 {
		t.Fatal("离线收益未封顶", ack)
	}
	if ack := h.send(&pb.UseCultivationPillReq{UID: testUID, RequestId: 4, PillId: testPillID}).(*pb.UseCultivationPillAck); ack.GetCode() != pb_common.ErrCode_OK || ack.GetData().GetProgress() != 600 {
		t.Fatal(ack)
	}
	h.expectAsset(testPillID, 1)
	if ack := h.send(&pb.CultivationBreakthroughReq{UID: testUID, RequestId: 6}).(*pb.CultivationBreakthroughAck); ack.GetData().GetRealmId() != 5 || ack.GetData().GetProgress() != 0 {
		t.Fatal(ack)
	}
	if ack := h.send(&pb.UseCultivationPillReq{UID: testUID, RequestId: 7, PillId: testPillID}).(*pb.UseCultivationPillAck); ack.GetCode() != pb_common.ErrCode_INVALID_ITEM_STATE {
		t.Fatal("最高境界不应继续服丹", ack)
	}

	encoded, err := bson.Marshal(data.DeepCopy())
	if err != nil {
		t.Fatal(err)
	}
	var restored player.Player
	if err := bson.Unmarshal(encoded, &restored); err != nil {
		t.Fatal(err)
	}
	if restored.GetCultivationMgr().GetRealmID() != 5 || restored.GetAssetMgr().Get(testPillID) != 1 {
		t.Fatal("修炼存档未保留境界或丹药数量")
	}
}
