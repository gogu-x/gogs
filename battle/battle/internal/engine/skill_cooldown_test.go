package engine

import (
	"testing"

	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
)

// TestRobotSkillCooldown 验证机器人选招和实际出手共用冷却终点，举刀时启动冷却。
func TestRobotSkillCooldown(t *testing.T) {
	setup := testSetup()
	heavy := setup.Units[1].BasicSkill
	heavy.ID, heavy.InitialCooldownMS, heavy.CooldownMS, heavy.WindupMS = "heavy", 2000, 6000, 1500
	setup.Units[1].ActiveSkills = []SkillConfig{heavy}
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
	spell := setup.Units[0].BasicSkill
	spell.ID, spell.InitialCooldownMS, spell.CooldownMS = "spell", 2000, 6000
	setup.Units[0].ActiveSkills = []SkillConfig{spell}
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
	gear := ally.BasicSkill
	gear.ID, gear.InitialCooldownMS = "gear", 3000
	ally.Speed *= 2
	ally.ActiveSkills = []SkillConfig{spell, gear}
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
		if guardInput(b, "ally", "gear", "d", uint64(i+3)).GetCode() != pb_common.ErrCode_OK {
			t.Fatalf("零常规冷却技能在 %d 毫秒应可释放", at)
		}
		if ready := b.Controls()[2].GetSkillReadyMs(); len(ready) != 1 || ready["spell"] != 9250 {
			t.Fatalf("零冷却技能不应影响其他技能的冷却: %v", ready)
		}
	}
}
