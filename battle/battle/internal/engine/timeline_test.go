package engine

import (
	"testing"

	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
)

// TestTimelineSameMillisecond 验证入队顺序与执行顺序不同时，先移除到期状态，再结算周期伤害和重击。
func TestTimelineSameMillisecond(t *testing.T) {
	b := guardBattle(t)
	b.setup.Strategies.Statuses = healthTestTicks{result: StatusTickResult{Damage: 7}}
	strike := guardInput(b, "d", "heavy", "a", 1)
	source, target := b.units[1], b.units[0]
	for _, config := range []StatusConfig{
		{ID: "dot", Kind: pb.StatusType_STATUS_TYPE_DOT, DurationMS: 3000, IntervalMS: 1500},
		{ID: "slow", Kind: pb.StatusType_STATUS_TYPE_ATTRIBUTE_MODIFIER, DurationMS: 1500},
	} {
		if err := b.applyStatus(source, target, "status", config); err != nil {
			t.Fatal(err)
		}
	}
	b.Flush()
	if next, ok := b.NextDueMS(); !ok || next != 1500 {
		t.Fatalf("首个任务应在第 1500 毫秒执行，实际 %d, %v", next, ok)
	}
	if got := b.AdvanceClock(1499); len(got) != 0 {
		t.Fatalf("不应提前结算 %v", got)
	}
	events := b.AdvanceClock(1500)
	if len(events) != 4 ||
		events[0].GetType() != pb.BattleEventType_BATTLE_EVENT_TYPE_STATUS_REMOVED || events[0].GetStatusId() != "slow" ||
		events[1].GetStatusId() != "dot" || events[1].GetHpAfter() != 93 || events[1].GetAction() != 0 ||
		events[2].GetSkillId() != "heavy" || events[2].GetHpAfter() != 83 || events[2].GetAction() != strike.GetAction() ||
		events[3].GetType() != pb.BattleEventType_BATTLE_EVENT_TYPE_ACTION_ENDED {
		t.Fatalf("同刻任务顺序或归属有误 %v", events)
	}
	if pending := b.Flush(); len(pending) != 0 {
		t.Fatalf("推进时钟返回的事件被重复读取 %v", pending)
	}
	b.AdvanceClock(1000)
	if b.ElapsedMS() != 1500 {
		t.Fatalf("不能回拨战斗时间 %d", b.ElapsedMS())
	}
}

// TestTimelineDeadline 优先判定时限，已排队且恰好在截止时刻生效的任务不能改变结局。
func TestTimelineDeadline(t *testing.T) {
	setup := testSetup()
	setup.Rules.MaxDurationMS = 100
	setup.Strategies.Statuses = healthTestTicks{result: StatusTickResult{Damage: 100}}
	setup.Units[0].InitialStatus = []StatusConfig{
		{ID: "slow", DurationMS: 100},
		{ID: "dot", Kind: pb.StatusType_STATUS_TYPE_DOT, DurationMS: 200, IntervalMS: 100},
	}
	b, err := NewBattle(setup)
	if err != nil {
		t.Fatal(err)
	}
	b.Flush()
	if events := b.AdvanceClock(101); len(events) != 0 || !b.InputDone() || b.ElapsedMS() != 100 {
		t.Fatalf("截止同刻仍执行了状态任务 %v", events)
	}
	if _, scheduled := b.NextDueMS(); scheduled {
		t.Fatal("终局不应继续安排唤醒")
	}
	result, err := b.Finalize()
	if err != nil || result.Outcome != pb.BattleOutcome_BATTLE_OUTCOME_DRAW || result.Units[0].GetHp() != 100 {
		t.Fatalf("超时判平失败 %v %v", result, err)
	}
}
