package engine

import (
	"testing"

	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
)

// TestRobotActionInterval 验证机器人仍在普攻和主动技能之间共用出手间隔。
func TestRobotActionInterval(t *testing.T) {
	setup := testSetup()
	skill := DamageSkillForTest("spell")
	setup.Units[1].Skills = setup.Units[1].Skills.WithActive([]SkillConfig{skill})
	b, err := NewBattle(setup)
	if err != nil {
		t.Fatal(err)
	}
	if ack := guardInput(b, "d", "basic", "a", 1); ack.GetCode() != pb_common.ErrCode_OK || ack.GetReadyMs() != 20 {
		t.Fatal("机器人普攻应按攻速排期", ack)
	}
	b.AdvanceClock(19)
	if ack := guardInput(b, "d", skill.ID, "a", 2); ack.GetCode() == pb_common.ErrCode_OK || ack.GetReadyMs() != 20 {
		t.Fatal("机器人不能提前释放主动技", ack)
	}
	b.AdvanceClock(20)
	if ack := guardInput(b, "d", skill.ID, "a", 3); ack.GetCode() != pb_common.ErrCode_OK || ack.GetReadyMs() != 40 ||
		len(b.Controls()[1].GetSkillReadyMs()) != 0 {
		t.Fatal("机器人主动技应只占用一次出手机会", ack)
	}
	if ack := guardInput(b, "d", "basic", "a", 4); ack.GetCode() == pb_common.ErrCode_OK || ack.GetReadyMs() != 40 {
		t.Fatal("机器人施法后不能立刻补普攻", ack)
	}
}

// TestRobotSkillCooldown 验证机器人选招和实际出手共用冷却终点，举刀时启动冷却。
func TestRobotSkillCooldown(t *testing.T) {
	setup := testSetup()
	heavy := DamageSkillForTest("heavy")
	heavy.InitialCooldownMS, heavy.CooldownMS, heavy.WindupMS = 2000, 6000, 1500
	setup.Units[1].Skills = setup.Units[1].Skills.WithActive([]SkillConfig{heavy})
	b, err := NewBattle(setup)
	if err != nil {
		t.Fatal(err)
	}
	if control := b.Controls()[1]; control.GetSkillReadyMs()["heavy"] != 2000 || control.GetEnteredMs() != 0 {
		t.Fatalf("开场快照缺少初始冷却: %v", control)
	}
	for i, at := range []int64{2000, 8000} {
		seq := uint64(i*2 + 1)
		b.AdvanceClock(at - 1)
		if _, ok := b.AvailableSkills("d")["heavy"]; ok || guardInput(b, "d", "heavy", "a", seq).GetCode() == pb_common.ErrCode_OK {
			t.Fatalf("机器人在 %d 毫秒提前使用重击", at-1)
		}
		b.AdvanceClock(at)
		if _, ok := b.AvailableSkills("d")["heavy"]; !ok || guardInput(b, "d", "heavy", "a", seq+1).GetCode() != pb_common.ErrCode_OK {
			t.Fatalf("机器人在 %d 毫秒应可使用重击", at)
		}
		events := b.Flush()
		if len(events) != 2 || events[1].GetType() != pb.BattleEventType_BATTLE_EVENT_TYPE_SKILL_USED ||
			events[1].GetSkillReadyMs() != at+6000 || events[1].GetImpactMs() != at+1500 {
			t.Fatalf("重击应从出手时刻开始冷却: %v", events)
		}
	}
}

// TestJoinedSkillCooldown 验证增援以本人入场时刻为准，架势、攻速与战中装备不重置技能冷却。
func TestJoinedSkillCooldown(t *testing.T) {
	setup := testSetup()
	spell := DamageSkillForTest("spell")
	spell.InitialCooldownMS, spell.CooldownMS = 2000, 6000
	setup.Units[0].Skills = setup.Units[0].Skills.WithActive([]SkillConfig{spell})
	b, err := NewBattle(setup)
	if err != nil {
		t.Fatal(err)
	}
	b.AdvanceClock(1250)
	ally := setup.Units[0]
	ally.InstanceID, ally.GuardEnabled = "ally", true
	if err := b.AddAttacker(ally, true); err != nil {
		t.Fatal(err)
	}
	controls := b.Controls()
	if controls[0].GetSkillReadyMs()["spell"] != 2000 || controls[2].GetEnteredMs() != 1250 || controls[2].GetSkillReadyMs()["spell"] != 3250 {
		t.Fatalf("同一技能的初始冷却应由各单位独立计算: %v", controls)
	}
	b.AdvanceClock(3250)
	if guardInput(b, "ally", "spell", "d", 1).GetCode() != pb_common.ErrCode_OK ||
		guardInput(b, "ally", "guard", "", 2).GetCode() != pb_common.ErrCode_OK {
		t.Fatal("到期后应可使用技能并独立开启架势")
	}
	b.AdvanceClock(3252)
	gear := DamageSkillForTest("gear")
	gear.InitialCooldownMS = 3000
	ally.Speed *= 2
	ally.Skills = ally.Skills.WithActive([]SkillConfig{spell, gear})
	grant := &pb.BattleGrant{GrantId: "gear", Effect: &pb.BattleGrant_EquipConfigId{EquipConfigId: 1}}
	if err := b.ApplyGrant("ally", grant, &ally, nil); err != nil {
		t.Fatal(err)
	}
	ctl := b.Controls()[2]
	if ctl.GetSkillReadyMs()["spell"] != 9250 || ctl.GetSkillReadyMs()["gear"] != 4250 ||
		ctl.GetGuardReadyMs() != 6250 || ctl.GetActionIntervalMs() != 5 {
		t.Fatalf("增益后应沿用原冷却，新增技能从入场时刻算起: %v", ctl)
	}
	for i, at := range []int64{4250, 4255} {
		b.AdvanceClock(at)
		seq := uint64(3 + 2*i)
		if ack := guardInput(b, "ally", "gear", "d", seq); ack.GetCode() != pb_common.ErrCode_OK || ack.GetReadyMs() != ctl.GetNextReadyMs() {
			t.Fatalf("零常规冷却技能在 %d 毫秒应可释放且不改动普攻时刻: %v", at, ack)
		}
		if ready := b.Controls()[2].GetSkillReadyMs(); len(ready) != 2 || ready["spell"] != 9250 || ready["gear"] != at+5 {
			t.Fatal("零常规冷却技能只限制自身，不能影响其他技能的冷却", ready)
		}
		b.AdvanceClock(at + 4)
		if guardInput(b, "ally", "gear", "d", seq+1).GetCode() == pb_common.ErrCode_OK {
			t.Fatal("零常规冷却技能不可在自身攻速间隔内重复施放")
		}
	}
}
