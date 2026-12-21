package engine

import (
	"testing"

	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
)

// TestScheduleSnapshotReportsSchedule 验证诊断快照包含出手计划、举刀状态和最近回执。
func TestScheduleSnapshotReportsSchedule(t *testing.T) {
	setup := testSetup()
	heavy := DamageSkillForTest("heavy")
	heavy.WindupMS = 1500
	setup.Units[1].Skills = setup.Units[1].Skills.WithActive([]SkillConfig{heavy})
	battle, err := NewBattle(setup)
	if err != nil {
		t.Fatal(err)
	}
	battle.AdvanceClock(100)
	elapsed, units := battle.ScheduleSnapshot()
	if elapsed != 100 || len(units) != 2 || units[0].ID != "a" || units[0].Team != pb.BattleTeam_BATTLE_TEAM_ATTACKER ||
		!units[0].Alive || units[0].HP != 100 || units[0].ReadyMS != 0 || units[0].Sequence != 0 {
		t.Fatalf("初始调度快照不完整: elapsed=%d units=%+v", elapsed, units)
	}
	if ack := battle.ApplyInput(&pb.BattleInputReq{BattleId: battle.ID(), UnitId: "a", SkillId: "basic", Sequence: 1}, pb.BattleTeam_BATTLE_TEAM_ATTACKER); ack.GetCode() != pb_common.ErrCode_OK {
		t.Fatalf("玩家首次出手被拒绝: %v", ack)
	}
	if _, units = battle.ScheduleSnapshot(); units[0].ReadyMS != 110 || units[0].Sequence != 1 ||
		units[0].LastCode != pb_common.ErrCode_OK || units[0].LastCurrentMS != 100 || units[0].LastReadyMS != 110 {
		t.Fatalf("成功出手未写入调度快照: %+v", units[0])
	}
	if ack := battle.ApplyInput(&pb.BattleInputReq{BattleId: battle.ID(), UnitId: "a", SkillId: "basic", Sequence: 2}, pb.BattleTeam_BATTLE_TEAM_ATTACKER); ack.GetCode() == pb_common.ErrCode_OK {
		t.Fatal("攻击间隔未到仍被接受")
	}
	if _, units = battle.ScheduleSnapshot(); units[0].Sequence != 2 || units[0].LastCode != pb_common.ErrCode_INVALID_BATTLE_REQUEST {
		t.Fatalf("被拒绝的输入未写入调度快照: %+v", units[0])
	}
	// 重击举刀：锁定后到命中前应可通过快照识别，并给出命中后的出手时间。
	if ack := battle.ApplyInput(&pb.BattleInputReq{BattleId: battle.ID(), UnitId: "d", SkillId: "heavy", Sequence: 1}, pb.BattleTeam_BATTLE_TEAM_DEFENDER); ack.GetCode() != pb_common.ErrCode_OK || ack.GetAction() == 0 {
		t.Fatalf("防守方重击未进入举刀: %v", ack)
	}
	if _, units = battle.ScheduleSnapshot(); !units[1].Windup || units[1].ReadyMS != 1620 {
		t.Fatalf("举刀调度不正确: %+v", units[1])
	}
}
