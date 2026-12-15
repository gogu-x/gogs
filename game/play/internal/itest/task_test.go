package itest

import (
	"testing"
	"time"

	"github.com/gogu-x/gogs/def"
	gameevent "github.com/gogu-x/gogs/game/event"
	"github.com/gogu-x/gogs/game/play/internal/logic"
	"github.com/gogu-x/gogs/game/play/internal/logic/cultivation"
	"github.com/gogu-x/gogs/game/play/internal/logic/task"
	"github.com/gogu-x/gogs/game/play/internal/player"
	"github.com/gogu-x/gogs/glconf"
	"github.com/gogu-x/gogs/pb/cspb/pb_auth"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
	"github.com/gogu-x/gogs/pb/cspb/pb_cultivation"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_task"
	"github.com/gogu-x/gogs/pb/sspb"
	"github.com/gogu-x/tree"
	"github.com/gogu-x/tree/comm"
	tasklib "github.com/gogu-x/tree/task"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// installTaskConfig 安装丹药资源、两个链式主线、一个不在链上的主线、一个每日和一个每周任务，并在测试结束时恢复原配置。
func installTaskConfig(t *testing.T) {
	t.Helper()
	installCultivationConfig(t)
	items, tasks := glconf.GetAllItemCfg(), glconf.GetAllTaskCfg()
	t.Cleanup(func() {
		_ = glconf.SetItemCfgForTest(items)
		_ = glconf.SetTaskCfgForTest(tasks)
	})
	reward := []*pb_common.RewardItem{{Id: testPillID, Count: 2}}
	steps := []error{
		glconf.SetItemCfgForTest([]*glconf.ItemCfg{{CfgID: testPillID, Type: 1}}),
		// 境界门槛容纳两枚丹药，便于连续服丹推进任务。
		glconf.SetCultivationRealmCfgForTest([]*glconf.CultivationRealmCfg{{CfgID: 2, NextID: 5, Required: 1200, PerMinute: 10}, {CfgID: 5}}),
		glconf.SetTaskCfgForTest([]*glconf.TaskCfg{
			{CfgID: 1, Category: 1, TaskType: int32(def.TaskUsePill), Target: 1, NextID: 2, Rewards: reward},
			{CfgID: 2, Category: 1, TaskType: int32(def.TaskUsePill), Params: []int32{testPillID}, Target: 1, Rewards: reward},
			{CfgID: 3, Category: 1, TaskType: int32(def.TaskUsePill), Params: []int32{1}, Target: 1, Rewards: reward},
			{CfgID: 101, Category: 2, TaskType: int32(def.TaskUsePill), Target: 1, Rewards: reward},
			{CfgID: 201, Category: 3, TaskType: int32(def.TaskUsePill), Target: 2, Rewards: reward},
		}),
	}
	for _, err := range steps {
		if err != nil {
			t.Fatal(err)
		}
	}
}

// ntfHas 判断本次操作是否推送了指定任务的状态。
func ntfHas(messages []*pb.TaskNtf, id int32, progress int64, claimed bool) bool {
	for _, ntf := range messages {
		if state := ntf.GetTask(); state != nil && state.GetId() == id {
			return state.GetProgress() == progress && state.GetClaimed() == claimed
		}
	}
	return false
}

// TestTask 验证系统动作按任务类型推进主线、每日、每周任务并推送任务通知，主线领奖后切换下一个，周期任务跨日、跨周重置，奖励发放到公共资源并推送。
func TestTask(t *testing.T) {
	installTaskConfig(t)
	data := logic.NewPlayerData(testUID)
	data.GetAssetMgr().Add(testPillID, 1)
	data.GetAssetMgr().PackChanges()
	h := newPlayerHarness(t, data)
	list := func(category pb.TaskCategory) map[int32]*pb.TaskState {
		t.Helper()
		ack := h.send(&pb.GetTaskListReq{UID: testUID, RequestId: 1, Category: category}).(*pb.GetTaskListAck)
		states := make(map[int32]*pb.TaskState, len(ack.GetTasks()))
		for _, state := range ack.GetTasks() {
			states[state.GetId()] = state
		}
		return states
	}
	claim := func(taskID int32) *pb.ClaimTaskAck {
		t.Helper()
		return h.send(&pb.ClaimTaskReq{UID: testUID, RequestId: 2, TaskId: taskID}).(*pb.ClaimTaskAck)
	}

	if states := list(pb.TaskCategory_TASK_CATEGORY_ALL); len(states) != 3 || states[1] == nil || states[2] != nil {
		t.Fatalf("主线只应显示当前任务: %v", states)
	}
	if ack := claim(1); ack.GetCode() != pb_common.ErrCode_TASK_NOT_COMPLETED || ack.GetTask() != nil {
		t.Fatalf("未完成任务应只返回错误码: %v", ack)
	}
	h.send(&pb_cultivation.GetCultivationReq{UID: testUID, RequestId: 3})
	if ack := claim(1); ack.GetCode() != pb_common.ErrCode_TASK_NOT_COMPLETED {
		t.Fatal("查询修炼数据不应推进任务", ack)
	}
	before := len(h.tasks)
	h.send(&pb_cultivation.UseCultivationPillReq{UID: testUID, RequestId: 4, PillId: testPillID})
	h.expectAsset(testPillID, 0)
	updates := h.tasks[before:]
	if len(updates) != 3 || !ntfHas(updates, 1, 1, false) || !ntfHas(updates, 101, 1, false) || !ntfHas(updates, 201, 1, false) {
		t.Fatalf("服丹后主线、每日和每周任务应各推送一条通知: %v", updates)
	}
	before = len(h.tasks)
	if ack := claim(1); ack.GetCode() != pb_common.ErrCode_OK || ack.GetTask().GetId() != 2 || len(ack.GetRewards()) != 1 {
		t.Fatal(ack)
	}
	h.expectAsset(testPillID, 2)
	updates = h.tasks[before:]
	if len(updates) != 2 || updates[0].GetRemovedTaskId() != 1 || !ntfHas(updates[1:], 2, 0, false) {
		t.Fatalf("主线领奖后通知应切换到下一个主线: %v", h.tasks)
	}
	if ack := claim(1); ack.GetCode() != pb_common.ErrCode_TASK_NOT_FOUND {
		t.Fatal("已完成的主线不应再领取", ack)
	}
	if ack := claim(3); ack.GetCode() != pb_common.ErrCode_TASK_NOT_FOUND {
		t.Fatal("不是当前主线的任务不可领取", ack)
	}
	if ack := claim(101); ack.GetCode() != pb_common.ErrCode_OK || !ack.GetTask().GetClaimed() {
		t.Fatal(ack)
	}
	h.expectAsset(testPillID, 4)
	if !ntfHas(h.tasks[len(h.tasks)-1:], 101, 1, true) {
		t.Fatalf("每日领奖后通知应标记已领取: %v", h.tasks)
	}
	before = len(h.tasks)
	if ack := claim(101); ack.GetCode() != pb_common.ErrCode_TASK_ALREADY_CLAIMED || len(h.tasks) != before {
		t.Fatal("重复领取不应推送任务通知", ack)
	}
	h.send(&pb_cultivation.UseCultivationPillReq{UID: testUID, RequestId: 5, PillId: testPillID})
	h.expectAsset(testPillID, 3)
	if states := list(pb.TaskCategory_TASK_CATEGORY_WEEKLY); states[201].GetProgress() != 2 || len(states) != 1 {
		t.Fatalf("服丹应推进每周任务: %v", states)
	}
	if ack := claim(2); ack.GetCode() != pb_common.ErrCode_OK || ack.GetTask() != nil {
		t.Fatal("最后一个主线领取后不应有下一个任务", ack)
	}
	h.expectAsset(testPillID, 5)
	if states := list(pb.TaskCategory_TASK_CATEGORY_MAIN); len(states) != 0 {
		t.Fatalf("主线全部完成后不应显示: %v", states)
	}

	encoded, err := bson.Marshal(data.DeepCopy())
	if err != nil {
		t.Fatal(err)
	}
	var restored player.Player
	if err := bson.Unmarshal(encoded, &restored); err != nil {
		t.Fatal(err)
	}
	m := restored.GetTaskMgr()
	main, daily, weekly := m.Main.Tasks[2], m.Daily.Tasks[101], m.Weekly.Tasks[201]
	if main == nil || daily == nil || weekly == nil || len(m.Main.Tasks) != 1 ||
		main.Status != tasklib.Rewarded || daily.Status != tasklib.Rewarded || weekly.Progress != 2 {
		t.Fatal("任务存档未保留主线、每日或每周状态")
	}

	h.advance(24 * 3600)
	if states := list(pb.TaskCategory_TASK_CATEGORY_DAILY); states[101].GetClaimed() || states[101].GetProgress() != 0 {
		t.Fatalf("跨日后每日任务应重置: %v", states)
	}
	h.advance(7 * 24 * 3600)
	if states := list(pb.TaskCategory_TASK_CATEGORY_WEEKLY); states[201].GetProgress() != 0 {
		t.Fatalf("跨周后每周任务应重置: %v", states)
	}
	if ack := h.send(&pb.GetTaskListReq{UID: testUID, RequestId: 5, Category: 9}).(*pb.GetTaskListAck); ack.GetCode() != pb_common.ErrCode_PARAM {
		t.Fatal(ack)
	}
}

// TestTaskForwardsActvEvent 验证玩家动作发布的任务事件同时转发给活动 Actor，登录事件不转发，由活动按登录生命周期自行计数。
func TestTaskForwardsActvEvent(t *testing.T) {
	installTaskConfig(t)
	actv := newRecorder(def.ActorActv)
	spawnRecorder(t, actv)
	data := logic.NewPlayerData(testUID)
	data.GetAssetMgr().Add(testPillID, 1)
	data.GetAssetMgr().PackChanges()
	h := newPlayerHarness(t, data)

	h.send(&pb_cultivation.UseCultivationPillReq{UID: testUID, RequestId: 1, PillId: testPillID})
	var forwarded []tasklib.Event
	deadline := time.After(time.Second)
	for len(forwarded) == 0 {
		select {
		case message := <-actv.received:
			event, ok := message.(*sspb.Event)
			if !ok || event.GetName() != gameevent.NameTaskProgress {
				continue
			}
			progress, valid := gameevent.ReadTask(event)
			if !valid || gameevent.PlayerUID(event) != testUID {
				t.Fatalf("活动任务事件无效: %v", event)
			}
			forwarded = append(forwarded, progress)
		case <-deadline:
			t.Fatal("超时未收到活动任务事件")
		}
	}
	if got := forwarded[0]; got.Goal != def.TaskUsePill || got.Param != testPillID || got.Count != 1 {
		t.Fatalf("活动任务事件内容错误: %+v", got)
	}

	tree.Send(h.pid, &pb_auth.LoginGameReq{UID: testUID})
	h.next()
	for {
		select {
		case message := <-actv.received:
			if event, ok := message.(*sspb.Event); ok && event.GetName() == gameevent.NameTaskProgress {
				t.Fatalf("登录不应转发任务事件: %v", event)
			}
		case <-time.After(100 * time.Millisecond):
			return
		}
	}
}

// TestTaskLoginOncePerDay 验证登录任务按有效登录天数计数：同一自然日多次登录只计一次，跨日后再计一次。
func TestTaskLoginOncePerDay(t *testing.T) {
	installTaskConfig(t)
	reward := []*pb_common.RewardItem{{Id: testPillID, Count: 1}}
	if err := glconf.SetTaskCfgForTest([]*glconf.TaskCfg{{CfgID: 301, Category: 3, TaskType: int32(def.TaskLogin), Target: 3, Rewards: reward}}); err != nil {
		t.Fatal(err)
	}
	h := newPlayerHarness(t, logic.NewPlayerData(testUID))
	login := func() {
		t.Helper()
		tree.Send(h.pid, &pb_auth.LoginGameReq{UID: testUID})
		if ack, ok := h.next().(*pb_auth.LoginGameAck); !ok || ack.GetCode() != pb_common.ErrCode_OK {
			t.Fatalf("登录失败: %v", ack)
		}
		h.next() // 登录后的全量资源推送。
	}
	progress := func() int64 {
		t.Helper()
		ack := h.send(&pb.GetTaskListReq{UID: testUID, RequestId: 1, Category: pb.TaskCategory_TASK_CATEGORY_WEEKLY}).(*pb.GetTaskListAck)
		if len(ack.GetTasks()) != 1 {
			t.Fatalf("每周登录任务缺失: %v", ack)
		}
		return ack.GetTasks()[0].GetProgress()
	}
	// 固定到周一中午，避免跨日推进时进入下一周。
	now := comm.Now()
	monday := comm.StartOfDay(now).AddDate(0, 0, -((int(now.Weekday()) + 6) % 7)).Add(12 * time.Hour)
	h.advance(monday.Unix() - now.Unix())
	login()
	login()
	if got := progress(); got != 1 {
		t.Fatalf("同一天多次登录应只计一次, progress=%v", got)
	}
	h.advance(24 * 3600)
	login()
	if got := progress(); got != 2 {
		t.Fatalf("跨日登录应再计一次, progress=%v", got)
	}
}

// TestTaskPublishCount 验证任务事件按调用方传入的数量推进进度并封顶，数量非正时忽略。
func TestTaskPublishCount(t *testing.T) {
	installTaskConfig(t)
	data := logic.NewPlayerData(testUID)
	task.Open(data)
	progress := func() int64 {
		t.Helper()
		task.Refresh(data)
		for _, state := range task.BuildList(data, task.CategoryWeekly) {
			if state.GetId() == 201 {
				return state.GetProgress()
			}
		}
		t.Fatal("每周任务缺失")
		return 0
	}
	task.Publish(data, task.Event{Goal: def.TaskUsePill, Count: 0, Param: testPillID})
	if got := progress(); got != 0 {
		t.Fatalf("数量为零不应推进, progress=%v", got)
	}
	task.Publish(data, task.Event{Goal: def.TaskUsePill, Count: 1, Param: testPillID})
	task.Publish(data, task.Event{Goal: def.TaskUsePill, Count: 5, Param: testPillID})
	if got := progress(); got != 2 {
		t.Fatalf("进度应按数量累加并封顶到目标值 2, progress=%v", got)
	}
}

// TestTaskStaleMain 验证存档中的未领取主线在配置删除后被移除，主线从当前配置中第一个有效任务重新开始。
func TestTaskStaleMain(t *testing.T) {
	installTaskConfig(t)
	data := logic.NewPlayerData(testUID)
	task.Open(data)
	task.Refresh(data)
	if states := task.BuildList(data, task.CategoryMain); len(states) != 1 || states[0].GetId() != 1 {
		t.Fatalf("应开启第一个主线: %v", states)
	}
	reward := []*pb_common.RewardItem{{Id: testPillID, Count: 1}}
	if err := glconf.SetTaskCfgForTest([]*glconf.TaskCfg{
		{CfgID: 2, Category: 1, TaskType: int32(def.TaskUsePill), Target: 1, Rewards: reward},
		{CfgID: 9, Category: 1, TaskType: 999, Target: 1, Rewards: reward},
	}); err != nil {
		t.Fatal(err)
	}
	task.Refresh(data)
	if states := task.BuildList(data, task.CategoryMain); len(states) != 1 || states[0].GetId() != 2 {
		t.Fatalf("配置删除的主线应被替换为第一个有效主线: %v", states)
	}
}

// TestUsePillDirectlyPublishesOnce 验证直接服丹会推进一次任务，丹药耗尽后再次调用不会计数。
func TestUsePillDirectlyPublishesOnce(t *testing.T) {
	installTaskConfig(t)
	p := logic.NewPlayerData(testUID)
	p.GetAssetMgr().Add(testPillID, 1)
	now := comm.Now()
	if code := cultivation.UsePill(p, testPillID, now); code != pb_common.ErrCode_OK {
		t.Fatal("首次服丹失败", code)
	}
	if code := cultivation.UsePill(p, testPillID, now); code != pb_common.ErrCode_ITEM_NOT_OWNED {
		t.Fatal("丹药耗尽后的错误码不符", code)
	}
	tasks := task.BuildList(p, task.CategoryWeekly)
	if len(tasks) != 1 || tasks[0].GetId() != 201 || tasks[0].GetProgress() != 1 {
		t.Fatalf("一次成功、一次失败应当只推进一次周任务: %v", tasks)
	}
}
