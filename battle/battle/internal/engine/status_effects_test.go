package engine_test

import (
	"github.com/gogu-x/gogs/battle/battle/internal/engine"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
	"testing"
)

// newStatusEffectBattle 使用默认策略创建双单位战斗，仅进攻方携带指定初始状态。
func newStatusEffectBattle(t *testing.T, status engine.StatusConfig) *engine.Battle {
	t.Helper()
	basic := engine.DamageSkillForTest("basic")
	active := engine.DamageSkillForTest("spell")
	active.CooldownMS = 3000
	b, err := engine.NewBattle(engine.Setup{
		BattleID: "status", Rules: engine.Rules{ATBThreshold: 10000}, Strategies: engine.DefaultStrategies(),
		Units: []engine.UnitConfig{
			{InstanceID: "hero", Team: pb.BattleTeam_BATTLE_TEAM_ATTACKER, MaxHP: 100, Attack: 25, Defense: 5, Speed: 100,
				Skills: engine.NewSkillSet(basic, []engine.SkillConfig{active}, nil), GuardEnabled: true, InitialStatus: []engine.StatusConfig{status}},
			{InstanceID: "enemy", Team: pb.BattleTeam_BATTLE_TEAM_DEFENDER, MaxHP: 100, Attack: 25, Defense: 5, Speed: 100, Skills: engine.NewSkillSet(basic, nil, nil)},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if initial := b.Flush(); len(initial) != 1 || initial[0].GetType() != pb.BattleEventType_BATTLE_EVENT_TYPE_STATUS_APPLIED ||
		initial[0].GetStatusId() != status.ID || initial[0].GetUpdatedControl() != nil {
		t.Fatalf("初始状态只应产生一次施加事件，控制数据由开场快照提供 %v", initial)
	}
	return b
}

// TestStatusSpeedExpiry 验证开场加速计入控制快照，到期时按剩余进度同步下一次普攻时间。
func TestStatusSpeedExpiry(t *testing.T) {
	b := newStatusEffectBattle(t, engine.StatusConfig{
		ID: "haste", Kind: pb.StatusType_STATUS_TYPE_ATTRIBUTE_MODIFIER,
		DurationMS: 25, Modifier: engine.AttributeModifier{SpeedFlat: 100},
	})
	if control := b.Controls()[0]; control.GetSpeed() != 200 || control.GetActionIntervalMs() != 50 {
		t.Fatalf("开场未计入加速 %v", control)
	}
	ack := b.ApplyInput(&pb.BattleInputReq{BattleId: b.ID(), UnitId: "hero", SkillId: "basic", Sequence: 1}, pb.BattleTeam_BATTLE_TEAM_ATTACKER)
	if ack.GetCode() != pb_common.ErrCode_OK || ack.GetReadyMs() != 50 {
		t.Fatalf("加速时普攻间隔错误 %v", ack)
	}
	b.Flush()
	events := b.AdvanceClock(25)
	if len(events) != 1 || events[0].GetType() != pb.BattleEventType_BATTLE_EVENT_TYPE_STATUS_REMOVED {
		t.Fatalf("应恰好移除一次加速状态 %v", events)
	}
	if control := events[0].GetUpdatedControl(); control.GetSpeed() != 100 || control.GetActionIntervalMs() != 100 ||
		control.GetNextReadyMs() != 75 || b.Controls()[0].GetNextReadyMs() != 75 {
		t.Fatalf("加速到期后应保留已经过的一半普攻进度 %v", control)
	}
}

// TestStatusActionRestrictions 验证沉默和眩晕分别拒绝、跳过或放行不同动作。
func TestStatusActionRestrictions(t *testing.T) {
	const (
		silence = pb.StatusType_STATUS_TYPE_SILENCE
		stun    = pb.StatusType_STATUS_TYPE_STUN
	)
	for _, tc := range []struct {
		kind  pb.StatusType
		skill string
		event pb.BattleEventType
		hp    int64
	}{
		{silence, "spell", 0, 100},
		{silence, "basic", pb.BattleEventType_BATTLE_EVENT_TYPE_DAMAGE, 80},
		{silence, "guard", pb.BattleEventType_BATTLE_EVENT_TYPE_GUARD_STARTED, 100},
		{stun, "spell", 0, 100},
		{stun, "basic", pb.BattleEventType_BATTLE_EVENT_TYPE_ACTION_SKIPPED, 100},
		{stun, "guard", 0, 100},
	} {
		t.Run(tc.kind.String()+"/"+tc.skill, func(t *testing.T) {
			b := newStatusEffectBattle(t, engine.StatusConfig{ID: "control", Kind: tc.kind, DurationMS: 2000})
			ack := b.ApplyInput(&pb.BattleInputReq{BattleId: b.ID(), UnitId: "hero", SkillId: tc.skill, Sequence: 1}, pb.BattleTeam_BATTLE_TEAM_ATTACKER)
			events := b.Flush()
			if len(b.Controls()[0].GetSkillReadyMs()) != 0 {
				t.Fatal("被拒绝或跳过的主动技能不应进入冷却")
			}
			if hp := b.UnitResults()[1].GetHp(); hp != tc.hp {
				t.Fatalf("敌方剩余生命 %d，预期 %d", hp, tc.hp)
			}
			if tc.event == 0 {
				if ack.GetCode() != pb_common.ErrCode_INVALID_BATTLE_REQUEST || len(events) != 0 {
					t.Fatalf("动作应被拒绝，实际 %v %v", ack, events)
				}
				return
			}
			for _, event := range events {
				if ack.GetCode() == pb_common.ErrCode_OK && event.GetType() == tc.event {
					return
				}
			}
			t.Fatalf("应接受动作并产生 %v，实际 %v %v", tc.event, ack, events)
		})
	}
}

// TestPlayerSkillCannotConsumeStun 验证重复施法无法跳过回合眩晕，解除后可以穿插普攻间隔施法。
func TestPlayerSkillCannotConsumeStun(t *testing.T) {
	b := newStatusEffectBattle(t, engine.StatusConfig{ID: "stun", Kind: pb.StatusType_STATUS_TYPE_STUN, DurationTurns: 1})
	input := func(seq uint64, skill string) *pb.BattleInputAck {
		return b.ApplyInput(&pb.BattleInputReq{BattleId: b.ID(), UnitId: "hero", SkillId: skill, Sequence: seq}, pb.BattleTeam_BATTLE_TEAM_ATTACKER)
	}
	for seq := uint64(1); seq <= 2; seq++ {
		if ack := input(seq, "spell"); ack.GetCode() == pb_common.ErrCode_OK || ack.GetReadyMs() != 0 {
			t.Fatal("眩晕期间主动技不应占用出手机会", ack)
		}
	}
	if statuses := b.StatusSnapshot(); len(statuses) != 1 || statuses[0].GetRemainingTurns() != 1 || len(b.Flush()) != 0 {
		t.Fatal("主动技不能消耗回合眩晕", statuses)
	}
	if ack := input(3, "basic"); ack.GetCode() != pb_common.ErrCode_OK || ack.GetReadyMs() != 100 ||
		len(b.StatusSnapshot()) != 0 || b.UnitResults()[1].GetHp() != 100 {
		t.Fatal("眩晕应仅跳过到期普攻", ack)
	}
	b.AdvanceClock(50)
	if ack := input(4, "spell"); ack.GetCode() != pb_common.ErrCode_OK || ack.GetReadyMs() != 100 || b.UnitResults()[1].GetHp() != 80 {
		t.Fatal("眩晕解除后可立即施法并保留普攻进度", ack)
	}
}

// TestTimedStatusTicks 验证周期效果只在到期前结算，伤害和治疗均按实际生命变化记录。
func TestTimedStatusTicks(t *testing.T) {
	for _, tc := range []struct {
		name    string
		kind    pb.StatusType
		event   pb.BattleEventType
		potency int64
		hp      [3]int64
	}{
		{"持续伤害", pb.StatusType_STATUS_TYPE_DOT, pb.BattleEventType_BATTLE_EVENT_TYPE_DAMAGE, 13, [3]int64{80, 67, 54}},
		{"持续治疗", pb.StatusType_STATUS_TYPE_HOT, pb.BattleEventType_BATTLE_EVENT_TYPE_HEAL, 13, [3]int64{80, 93, 100}},
		{"致命伤害", pb.StatusType_STATUS_TYPE_DOT, pb.BattleEventType_BATTLE_EVENT_TYPE_DAMAGE, 45, [3]int64{80, 35, 0}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := newStatusEffectBattle(t, engine.StatusConfig{ID: "pulse", Kind: tc.kind, Potency: tc.potency, DurationMS: 3000, IntervalMS: 1000})
			ack := b.ApplyInput(&pb.BattleInputReq{BattleId: b.ID(), UnitId: "enemy", SkillId: "basic", Sequence: 1}, pb.BattleTeam_BATTLE_TEAM_DEFENDER)
			b.Flush()
			if ack.GetCode() != pb_common.ErrCode_OK || b.UnitResults()[0].GetHp() != tc.hp[0] {
				t.Fatal("首击应造成 20 点伤害", ack)
			}
			for i := 1; i <= 2; i++ {
				at := int64(i * 1000)
				before, after := tc.hp[i-1], tc.hp[i]
				events := b.AdvanceClock(at)
				if len(events) != 1 || events[0].GetType() != tc.event || events[0].GetElapsedMs() != at || events[0].GetStatusType() != tc.kind ||
					events[0].GetAmount() != max(before-after, after-before) || events[0].GetHpBefore() != before || events[0].GetHpAfter() != after || b.UnitResults()[0].GetHp() != after {
					t.Fatalf("第 %d 次结算应从 %d 变为 %d，实际 %v", i, before, after, events)
				}
			}
			if tc.hp[2] > 0 {
				if events := b.AdvanceClock(3000); len(events) != 1 || events[0].GetType() != pb.BattleEventType_BATTLE_EVENT_TYPE_STATUS_REMOVED {
					t.Fatalf("到期时应只移除状态，实际 %v", events)
				}
			}
		})
	}
}
