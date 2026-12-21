package engine

import (
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
	"testing"

	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
)

// TestUnitRealmSnapshots 验证双方角色和增援在入场、状态更新及重连时保留各自的修炼境界。
func TestUnitRealmSnapshots(t *testing.T) {
	setup := testSetup()
	setup.Units[0].CultivationRealmID = 5
	setup.Units[1].CultivationRealmID = 12
	b, err := NewBattle(setup)
	if err != nil {
		t.Fatal(err)
	}
	ally := setup.Units[0]
	ally.InstanceID, ally.CultivationRealmID, ally.GuardEnabled = "ally", 20, true
	if err := b.AddAttacker(ally, true); err != nil {
		t.Fatal(err)
	}
	if events := b.Flush(); len(events) != 1 || events[0].GetJoinedUnit().GetCultivationRealmId() != 20 {
		t.Fatalf("增援入场境界错误：%v", events)
	}
	if ack := guardInput(b, "ally", "guard", "", 1); ack.GetCode() != pb_common.ErrCode_OK {
		t.Fatal(ack)
	}
	if events := b.Flush(); len(events) != 1 || events[0].GetUpdatedUnit().GetCultivationRealmId() != 20 {
		t.Fatalf("增援架势更新丢失境界：%v", events)
	}
	units := b.UnitResults()
	if len(units) != 3 || units[0].GetCultivationRealmId() != 5 || units[1].GetCultivationRealmId() != 12 || units[2].GetCultivationRealmId() != 20 {
		t.Fatalf("重连全场快照未保留每个角色的境界：%v", units)
	}
}

// TestInteractiveCommands 验证即时战斗对动作指令的处理。
func TestInteractiveCommands(t *testing.T) {
	setup := testSetup()
	skill := DamageSkillForTest("equipped-skill")
	skill.CooldownMS = 3000
	setup.Units[0].Skills = setup.Units[0].Skills.WithActive([]SkillConfig{skill})
	b, err := NewBattle(setup)
	if err != nil {
		t.Fatal(err)
	}
	if due, ok := b.NextDueMS(); !ok || due != defaultDurationMS {
		t.Fatal("没有状态任务时应只等待战斗截止")
	}
	input := func(seq uint64, skill, target string) *pb.BattleInputAck {
		return b.ApplyInput(&pb.BattleInputReq{BattleId: b.ID(), UnitId: "a", Sequence: seq, SkillId: skill, TargetId: target}, pb.BattleTeam_BATTLE_TEAM_ATTACKER)
	}
	if input(2, "unknown", "d").GetCode() == pb_common.ErrCode_OK || input(3, "basic", "a").GetCode() == pb_common.ErrCode_OK {
		t.Fatal("非法动作被接受")
	}
	if b.ApplyInput(&pb.BattleInputReq{BattleId: b.ID(), UnitId: "d", Sequence: 1, SkillId: "basic"}, pb.BattleTeam_BATTLE_TEAM_ATTACKER).GetCode() == pb_common.ErrCode_OK {
		t.Fatal("越权控制防守方")
	}
	b.AdvanceClock(123)
	ack := input(4, skill.ID, "d")
	hp := b.UnitResults()[1].GetHp()
	if ack.GetCode() != pb_common.ErrCode_OK || hp >= 100 || ack.GetReadyMs() != 0 {
		t.Fatalf("开场施法应即时生效并保留首击 %v hp=%d", ack, hp)
	}
	if input(4, skill.ID, "d").GetAction() != ack.GetAction() || b.UnitResults()[1].GetHp() != hp {
		t.Fatal("重复结算")
	}
	if basic := input(5, "basic", "d"); basic.GetCode() != pb_common.ErrCode_OK || basic.GetReadyMs() != 133 {
		t.Fatal("施法后同一毫秒应能普攻", basic)
	}
	b.AdvanceClock(132)
	if input(6, "basic", "d").GetCode() == pb_common.ErrCode_OK {
		t.Fatal("未到攻击间隔就再次出手")
	}
	b.AdvanceClock(133)
	if input(7, skill.ID, "d").GetCode() == pb_common.ErrCode_OK || input(8, "basic", "d").GetCode() != pb_common.ErrCode_OK {
		t.Fatal("技能冷却期间应可普攻")
	}
	b.AdvanceClock(3122)
	if input(9, skill.ID, "d").GetCode() == pb_common.ErrCode_OK || b.Controls()[0].GetSkillReadyMs()[skill.ID] != 3123 {
		t.Fatal("到期前一毫秒仍在冷却，普攻和重复指令不应改变冷却终点")
	}
	b.AdvanceClock(3123)
	if len(b.Controls()[0].GetSkillReadyMs()) != 0 || input(10, skill.ID, "d").GetCode() != pb_common.ErrCode_OK {
		t.Fatal("停手期间技能应按时间恢复，到期即可重新释放")
	}
}

// TestPlayerBasicAndSkillsIndependent 验证多技能可穿插普攻，交错重发不重复结算或改写截止时刻。
func TestPlayerBasicAndSkillsIndependent(t *testing.T) {
	setup := testSetup()
	setup.Rules.ATBThreshold = 100000
	first, second := DamageSkillForTest("first"), DamageSkillForTest("second")
	first.CooldownMS = 3000
	second.CooldownMS = 6000
	setup.Units[0].Skills = setup.Units[0].Skills.WithActive([]SkillConfig{first, second})
	b, err := NewBattle(setup)
	if err != nil {
		t.Fatal(err)
	}
	basic := guardInput(b, "a", "basic", "d", 1)
	spell := guardInput(b, "a", first.ID, "d", 2)
	if basic.GetCode() != pb_common.ErrCode_OK || spell.GetCode() != pb_common.ErrCode_OK ||
		basic.GetReadyMs() != 1000 || spell.GetReadyMs() != 1000 || b.UnitResults()[1].GetHp() != 60 {
		t.Fatal("同一毫秒先普攻再施法应分别命中", basic, spell)
	}
	b.AdvanceClock(999)
	last := guardInput(b, "a", second.ID, "d", 3)
	if last.GetCode() != pb_common.ErrCode_OK || last.GetReadyMs() != 1000 || guardInput(b, "a", "basic", "d", 1) != basic {
		t.Fatal("普攻到期前可连用不同技能，仍应保留普攻回执", last)
	}
	control := b.Controls()[0]
	if control.GetNextReadyMs() != 1000 || control.GetLastInputSequence() != 3 ||
		control.GetSkillReadyMs()[first.ID] != 3000 || control.GetSkillReadyMs()[second.ID] != 6999 {
		t.Fatal("重连快照应区分普攻和每个技能的冷却", control)
	}
	if ack := guardInput(b, "a", "basic", "d", 4); ack.GetCode() == pb_common.ErrCode_OK || ack.GetReadyMs() != 1000 {
		t.Fatal("主动技能不能提前刷新普攻", ack)
	}
	b.AdvanceClock(1000)
	next := guardInput(b, "a", "basic", "d", 5)
	if next.GetCode() != pb_common.ErrCode_OK || next.GetReadyMs() != 2000 || b.UnitResults()[1].GetHp() != 20 {
		t.Fatal("主动技能不能推迟普攻", next)
	}
	b.Flush()
	if guardInput(b, "a", second.ID, "d", 3) != last || guardInput(b, "a", first.ID, "d", 2).GetCode() == pb_common.ErrCode_OK ||
		len(b.Flush()) != 0 || b.Controls()[0].GetNextReadyMs() != 2000 || b.Controls()[0].GetLastInputSequence() != 5 {
		t.Fatal("重发只返回最近一次技能回执，更早的旧输入不能执行或回退普攻")
	}
}

// TestStatusExpiresBeforeInputAtSameMillisecond 验证同一毫秒先移除到期状态，再结算玩家动作。
func TestStatusExpiresBeforeInputAtSameMillisecond(t *testing.T) {
	setup := testSetup()
	setup.Units[0].InitialStatus = []StatusConfig{{ID: "silence", Kind: pb.StatusType_STATUS_TYPE_SILENCE, DurationMS: 73}}
	active := DamageSkillForTest("spell")
	setup.Units[0].Skills = setup.Units[0].Skills.WithActive([]SkillConfig{active})
	b, err := NewBattle(setup)
	if err != nil {
		t.Fatal(err)
	}
	req := &pb.BattleInputReq{BattleId: b.ID(), UnitId: "a", SkillId: active.ID, Sequence: 1}
	b.AdvanceClock(72)
	if len(b.StatusSnapshot()) != 1 {
		t.Fatal("沉默应持续到第 73 毫秒")
	}
	events := b.AdvanceClock(73)
	if len(events) == 0 || events[len(events)-1].GetType() != pb.BattleEventType_BATTLE_EVENT_TYPE_STATUS_REMOVED {
		t.Fatal("到期时应先产生移除事件")
	}
	ack := b.ApplyInput(req, pb.BattleTeam_BATTLE_TEAM_ATTACKER)
	if ack.GetCode() != pb_common.ErrCode_OK || ack.GetCurrentMs() != 73 || b.UnitResults()[1].GetHp() >= 100 {
		t.Fatalf("状态到期后技能应立即生效: %v", ack)
	}
}

// TestBattleDuration 验证连续出手和增援不会改变初始截止时间。
func TestBattleDuration(t *testing.T) {
	setup := testSetup()
	setup.Rules.MaxDurationMS = 1000
	setup.Units[1].MaxHP = 100000
	b, err := NewBattle(setup)
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 30; i++ {
		b.AdvanceClock(int64(i * 10))
		ack := b.ApplyInput(&pb.BattleInputReq{BattleId: b.ID(), UnitId: "a", SkillId: "basic", Sequence: uint64(i)}, pb.BattleTeam_BATTLE_TEAM_ATTACKER)
		if ack.GetCode() != pb_common.ErrCode_OK {
			t.Fatalf("第 %d 次出手失败", i)
		}
	}
	ally := setup.Units[0]
	ally.InstanceID = "ally"
	if err := b.AddAttacker(ally, true); err != nil {
		t.Fatal(err)
	}
	b.AdvanceClock(999)
	if b.InputDone() {
		t.Fatal("提前结束")
	}
	b.AdvanceClock(1200)
	result, err := b.Finalize()
	if err != nil || !b.InputDone() || result.ElapsedMs != 1000 || result.Outcome != pb.BattleOutcome_BATTLE_OUTCOME_DRAW {
		t.Fatalf("超时结算异常：%v %v", result.Outcome, err)
	}
}
