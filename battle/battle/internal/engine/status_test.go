package engine

import (
	"testing"

	"github.com/gogu-x/gogs/battle/battle/internal/skill"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
)

// TestTimedStatusRefreshAndRemoval 验证定时状态的刷新与到期移除。
func TestTimedStatusRefreshAndRemoval(t *testing.T) {
	setup := testSetup()
	b, err := NewBattle(setup)
	if err != nil {
		t.Fatal(err)
	}
	source, target := b.units[0], b.units[1]
	config := StatusConfig{ID: "slow", DurationMS: 300}
	if err := b.applyStatus(source, target, "skill", config); err != nil {
		t.Fatal(err)
	}
	id := target.Statuses[0].InstanceID
	b.AdvanceClock(101)
	if err := b.applyStatus(source, target, "skill", config); err != nil {
		t.Fatal(err)
	}
	if len(target.Statuses) != 1 || target.Statuses[0].InstanceID != id || target.Statuses[0].Version != 2 {
		t.Fatalf("刷新应复用实例并增加版本: %+v", target.Statuses)
	}
	b.AdvanceClock(300)
	if b.elapsedMS != 300 || len(target.Statuses) != 1 {
		t.Fatal("旧到期任务误删刷新后的状态")
	}
	b.AdvanceClock(401)
	if b.elapsedMS != 401 || len(target.Statuses) != 0 {
		t.Fatal("刷新后的状态没有按时移除")
	}
	removed := 0
	for _, event := range b.events {
		if event.GetType() == pb.BattleEventType_BATTLE_EVENT_TYPE_STATUS_REMOVED {
			removed++
			if event.GetStatusVersion() != 2 || event.GetStatusInstanceId() != id {
				t.Fatal("移除元数据错误")
			}
		}
	}
	if removed != 1 {
		t.Fatalf("移除次数=%d", removed)
	}
}

// TestTimedStatusSeparateSourcesAndEarlyRemoval 验证不同来源的状态独立生效且可以提前移除。
func TestTimedStatusSeparateSourcesAndEarlyRemoval(t *testing.T) {
	setup := testSetup()
	b, err := NewBattle(setup)
	if err != nil {
		t.Fatal(err)
	}
	target := b.units[1]
	config := StatusConfig{ID: "slow", DurationMS: 201}
	for _, source := range b.units {
		if err := b.applyStatus(source, target, "skill", config); err != nil {
			t.Fatal(err)
		}
	}
	if len(target.Statuses) != 2 || target.Statuses[0].InstanceID == target.Statuses[1].InstanceID {
		t.Fatal("不同来源应为独立实例")
	}
	if target.Statuses[0].ExpireMs != 201 {
		t.Fatal("到期时间应精确到毫秒")
	}
	b.removeStatus(target, target.Statuses[0].InstanceID)
	b.AdvanceClock(201)
	if len(target.Statuses) != 0 {
		t.Fatal("剩余实例未到期")
	}
	removed := 0
	for _, event := range b.events {
		if event.GetType() == pb.BattleEventType_BATTLE_EVENT_TYPE_STATUS_REMOVED {
			removed++
		}
	}
	if removed != 2 {
		t.Fatalf("提前移除后不应重复移除，次数=%d", removed)
	}
}

// TestStatusDurationValidation 验证状态持续时间配置的校验规则。
func TestStatusDurationValidation(t *testing.T) {
	invalid := []StatusConfig{
		{}, {DurationMS: -1}, {DurationTurns: -1}, {DurationMS: 100, DurationTurns: 1},
		{DurationTurns: 1, IntervalMS: 100}, {DurationMS: 100, IntervalMS: -1},
		{DurationMS: 100, Kind: pb.StatusType_STATUS_TYPE_DOT},
		{DurationMS: 100, Kind: pb.StatusType_STATUS_TYPE_HOT},
		{DurationMS: 100, IntervalMS: 10},
	}
	for _, config := range invalid {
		if config.Validate() == nil {
			t.Fatalf("应拒绝配置: %+v", config)
		}
	}
	for _, config := range []StatusConfig{{DurationTurns: 1}, {DurationMS: 100}, {DurationMS: 100, IntervalMS: 10, Kind: pb.StatusType_STATUS_TYPE_DOT}} {
		if err := config.Validate(); err != nil {
			t.Fatal(err)
		}
	}
}

// TestStatusRefreshRestartsTicks 验证不同来源刷新共享状态后，只有新版本按续期时刻重新计时并保留来源。
func TestStatusRefreshRestartsTicks(t *testing.T) {
	b := guardBattle(t)
	b.setup.Strategies.Statuses = healthTestTicks{result: StatusTickResult{Damage: 7}}
	target := b.units[1]
	dot := StatusConfig{ID: "dot", Kind: pb.StatusType_STATUS_TYPE_DOT, Shared: true, DurationMS: 600, IntervalMS: 200}
	if err := b.applyStatusFrom(b.units[0], target, "first", dot, &passiveReport{id: 9001}); err != nil {
		t.Fatal(err)
	}
	first := b.StatusSnapshot()
	b.AdvanceClock(100)
	if err := b.applyStatusFrom(b.units[2], target, "second", dot, &passiveReport{id: 9001}); err != nil {
		t.Fatal(err)
	}
	current := b.StatusSnapshot()
	if len(first) != 1 || len(current) != 1 || first[0].GetInstanceId() != current[0].GetInstanceId() ||
		first[0].GetVersion() != 1 || current[0].GetVersion() != 2 || current[0].GetExpireMs() != 700 {
		t.Fatalf("续期前后快照错误 %v %v", first, current)
	}
	b.Flush()
	if got := b.AdvanceClock(299); len(got) != 0 {
		t.Fatalf("续期前的旧周期任务仍然执行 %v", got)
	}
	events := b.AdvanceClock(700)
	if len(events) != 3 || events[0].GetElapsedMs() != 300 || events[1].GetElapsedMs() != 500 ||
		events[2].GetElapsedMs() != 700 || events[2].GetType() != pb.BattleEventType_BATTLE_EVENT_TYPE_STATUS_REMOVED ||
		target.HP != 86 || len(b.StatusSnapshot()) != 0 {
		t.Fatalf("普通状态应在到期前生效两次并移除 %v", events)
	}
	for _, event := range events {
		if event.GetActorId() != "ally" || event.GetSkillId() != "second" || event.GetPassiveId() != 9001 ||
			event.GetStatusVersion() != 2 || event.GetStatusInstanceId() != current[0].GetInstanceId() ||
			len(event.GetTriggeredPassiveIds()) != 0 {
			t.Fatalf("周期战报应沿用最新施加者及版本且不重复提示 %v", event)
		}
	}
}

// TestStatusRefreshDuringLastTick 验证阶段技能的最后一跳触发同源续期时，旧到期任务不能移除新版本。
func TestStatusRefreshDuringLastTick(t *testing.T) {
	b, err := NewBattle(testSetup())
	if err != nil {
		t.Fatal(err)
	}
	owner, target := b.units[0], b.units[1]
	apply := func() {
		b.putAura(target, &PassiveAura{owner: owner, id: 9002, AuraInfo: skill.AuraInfo{Value: 1000}}, 1000,
			pb.StatusType_STATUS_TYPE_DOT, AttributeModifier{})
	}
	apply()
	b.OnDamage(func(_ EventContext) {
		if b.ElapsedMS() == 1000 {
			apply()
		}
	})
	b.Flush()
	first := b.AdvanceClock(1000)
	if len(first) != 2 || first[0].GetType() != pb.BattleEventType_BATTLE_EVENT_TYPE_DAMAGE ||
		first[0].GetStatusVersion() != 1 || first[1].GetType() != pb.BattleEventType_BATTLE_EVENT_TYPE_STATUS_APPLIED ||
		first[1].GetStatusVersion() != 2 || first[1].GetStatusExpireMs() != 2000 || len(b.StatusSnapshot()) != 1 {
		t.Fatalf("最后一跳续期后的状态未保留 %v", first)
	}
	second := b.AdvanceClock(2000)
	if len(second) != 2 || second[0].GetStatusVersion() != 2 ||
		second[1].GetType() != pb.BattleEventType_BATTLE_EVENT_TYPE_STATUS_REMOVED ||
		second[1].GetStatusInstanceId() != first[0].GetStatusInstanceId() ||
		target.HP != 60 || len(b.StatusSnapshot()) != 0 {
		t.Fatalf("续期版本未正常结算或移除 %v", second)
	}
}
