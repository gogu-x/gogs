package itest

import (
	"testing"

	"github.com/gogu-x/gogs/def"
	"github.com/gogu-x/gogs/game/play/internal/logic"
	"github.com/gogu-x/gogs/game/play/internal/logic/task"
	"github.com/gogu-x/gogs/game/play/internal/player"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
	tasklib "github.com/gogu-x/tree/task"
)

// 测试用接入系统的常量。
const (
	testCollectCategory int32  = 100 // 测试收集系统的分类编号，与内置分类不冲突。
	testCollectTaskID   uint64 = 1   // 测试收集系统中唯一任务的编号。
)

// testCollect 模拟一个独立模块接入任务中心：存档由模块自己保存，推送和发奖使用模块自己的实现。
type testCollect struct {
	states   map[uint64]*tasklib.State // 按玩家编号保存的任务存档。
	notified int                       // Notify 被调用的次数。
	granted  int                       // Grant 被调用的次数。
}

// collect 是注册到任务中心的测试收集系统，各测试开始时调用 reset 清空。
var collect = &testCollect{states: map[uint64]*tasklib.State{}}

// init 在包初始化时把测试收集系统注册到任务中心，与业务模块的接入方式一致。
func init() {
	task.MustRegisterSystem(task.System{
		Category: testCollectCategory,
		Name:     "itest_collect",
		State:    collect.state,
		Sync:     collect.sync,
		Grant:    collect.grant,
		Notifier: collect,
	})
}

// reset 清空测试收集系统的存档和计数。
func (c *testCollect) reset() {
	c.states, c.notified, c.granted = map[uint64]*tasklib.State{}, 0, 0
}

// state 返回玩家的收集任务存档，没有时创建。
func (c *testCollect) state(p *player.Player) *tasklib.State {
	uid := p.GetUID()
	if s, ok := c.states[uid]; ok {
		return s
	}
	s := &tasklib.State{}
	c.states[uid] = s
	return s
}

// sync 在没有任务时开启一个“服丹两次”的收集任务。
func (c *testCollect) sync(_ *player.Player, component *tasklib.Component, now int64) {
	if len(component.Snapshot()) == 0 {
		component.Add(tasklib.Instance{ID: testCollectTaskID, ConfigID: 1, Goal: def.TaskUsePill, Target: 2}, now)
	}
}

// grant 记录发奖次数并返回成功。
func (c *testCollect) grant(*player.Player, tasklib.Instance) pb_common.ErrCode {
	c.granted++
	return pb_common.ErrCode_OK
}

// Notify 记录推送次数。
func (c *testCollect) Notify(*player.Player, tasklib.Change) {
	c.notified++
}

// TestTaskRegisteredSystem 验证独立模块注册后，其他模块发布的事件能推进该系统任务、每次变化立即推送、领奖走系统自己的发奖。
func TestTaskRegisteredSystem(t *testing.T) {
	installTaskConfig(t)
	collect.reset()
	data := logic.NewPlayerData(testUID)
	task.Open(data)
	progress := func() int64 {
		t.Helper()
		instance, ok := data.GetTaskCenter().GetComponent(testCollectCategory).Get(testCollectTaskID)
		if !ok {
			t.Fatal("收集任务缺失")
		}
		return instance.Progress
	}

	task.Refresh(data)
	if got := progress(); got != 0 || collect.notified != 1 {
		t.Fatalf("刷新后应开启收集任务并推送一次, progress=%v notified=%v", got, collect.notified)
	}
	task.Publish(data, task.Event{Goal: def.TaskUsePill, Count: 1, Param: testPillID})
	if got := progress(); got != 1 || collect.notified != 2 {
		t.Fatalf("事件应推进收集任务并推送一次, progress=%v notified=%v", got, collect.notified)
	}
	if code := task.Claim(data, testCollectCategory, testCollectTaskID); code != pb_common.ErrCode_TASK_NOT_COMPLETED || collect.granted != 0 {
		t.Fatalf("未完成的收集任务不可领取, code=%v granted=%v", code, collect.granted)
	}
	task.Publish(data, task.Event{Goal: def.TaskUsePill, Count: 1, Param: testPillID})
	if code := task.Claim(data, testCollectCategory, testCollectTaskID); code != pb_common.ErrCode_OK || collect.granted != 1 {
		t.Fatalf("完成的收集任务应由系统发奖, code=%v granted=%v", code, collect.granted)
	}
	if code := task.Claim(data, 999, testCollectTaskID); code != pb_common.ErrCode_TASK_NOT_FOUND {
		t.Fatalf("未注册分类应返回任务不存在, code=%v", code)
	}

	task.Open(data)
	before := collect.notified
	task.Publish(data, task.Event{Goal: def.TaskUsePill, Count: 1, Param: testPillID})
	if collect.notified != before {
		t.Fatalf("已领取任务不应再推进或推送, notified=%v before=%v", collect.notified, before)
	}
	if data.DeepCopy().GetTaskCenter() != nil {
		t.Fatal("存盘快照不应包含任务中心")
	}
}
