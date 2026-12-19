package engine_test

import (
	"testing"

	"github.com/gogu-x/gogs/battle/battle/internal/battleconfig"
	"github.com/gogu-x/gogs/battle/battle/internal/engine"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
)

// TestTimedStunOnlySkipsAffectedActor 验证真实限时眩晕只跳过玩家动作，其他单位仍可连续伤害玩家。
func TestTimedStunOnlySkipsAffectedActor(t *testing.T) {
	basic := engine.SkillConfig{
		ID: "basic", TargetRule: pb.TargetRule_TARGET_RULE_ENEMY_SINGLE,
		Effects: []engine.EffectConfig{{Kind: pb.EffectType_EFFECT_TYPE_DAMAGE, CoefficientPermille: 1000}},
	}
	stun := engine.StatusConfig{ID: "timed-stun", Kind: pb.StatusType_STATUS_TYPE_STUN, DurationMS: 250}
	stunSkill := engine.SkillConfig{
		ID: "stun", TargetRule: pb.TargetRule_TARGET_RULE_ENEMY_SINGLE,
		Effects: []engine.EffectConfig{{Kind: pb.EffectType_EFFECT_TYPE_APPLY_STATUS, Status: &stun}},
	}
	battle, err := engine.NewBattle(engine.Setup{
		BattleID: "timed-stun-isolation", Seed: 1,
		Rules:      engine.Rules{ATBThreshold: 10000, MaxDurationMS: 1000},
		Strategies: battleconfig.DefaultStrategies(),
		Units: []engine.UnitConfig{
			{InstanceID: "player", Team: pb.BattleTeam_BATTLE_TEAM_ATTACKER, MaxHP: 1000, Attack: 20, Speed: 100, BasicSkill: basic},
			{InstanceID: "enemy-1", Team: pb.BattleTeam_BATTLE_TEAM_DEFENDER, Position: 1, MaxHP: 1000, Attack: 20, Speed: 100, BasicSkill: basic, ActiveSkills: []engine.SkillConfig{stunSkill}},
			{InstanceID: "enemy-2", Team: pb.BattleTeam_BATTLE_TEAM_DEFENDER, Position: 2, MaxHP: 1000, Attack: 30, Speed: 100, BasicSkill: basic},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	var events []*pb.BattleEvent
	act := func(unit, skill string, sequence uint64, team pb.BattleTeam) uint64 {
		t.Helper()
		ack := battle.ApplyInput(&pb.BattleInputReq{BattleId: battle.ID(), UnitId: unit, SkillId: skill, Sequence: sequence}, team)
		if ack.GetCode() != pb_common.ErrCode_OK || ack.GetAction() == 0 {
			t.Fatalf("单位 %s 的第 %d 次动作被拒绝: %v", unit, sequence, ack)
		}
		events = append(events, battle.Flush()...)
		return ack.GetAction()
	}
	act("enemy-1", "stun", 1, pb.BattleTeam_BATTLE_TEAM_DEFENDER)
	statuses := battle.StatusSnapshot()
	if len(statuses) != 1 || statuses[0].GetUnitId() != "player" || statuses[0].GetSourceId() != "enemy-1" ||
		statuses[0].GetExpireMs() != 250 || statuses[0].GetRemainingTurns() != 0 {
		t.Fatalf("眩晕归属或限时状态不正确: %v", statuses)
	}
	act("player", "basic", 1, pb.BattleTeam_BATTLE_TEAM_ATTACKER)
	act("enemy-2", "basic", 1, pb.BattleTeam_BATTLE_TEAM_DEFENDER)
	for sequence := uint64(2); sequence <= 3; sequence++ {
		events = append(events, battle.AdvanceClock(int64(sequence-1)*100)...)
		act("player", "basic", sequence, pb.BattleTeam_BATTLE_TEAM_ATTACKER)
		act("enemy-1", "basic", sequence, pb.BattleTeam_BATTLE_TEAM_DEFENDER)
		act("enemy-2", "basic", sequence, pb.BattleTeam_BATTLE_TEAM_DEFENDER)
	}
	hits := map[string]int{}
	skipped := 0
	for _, event := range events {
		switch event.GetType() {
		case pb.BattleEventType_BATTLE_EVENT_TYPE_ACTION_SKIPPED:
			if event.GetActorId() != "player" || event.GetTargetId() != "enemy-1" {
				t.Fatalf("只应跳过眩晕玩家，原目标仍可行动: %v", event)
			}
			skipped++
		case pb.BattleEventType_BATTLE_EVENT_TYPE_DAMAGE:
			if event.GetTargetId() != "player" || event.GetHpAfter() >= event.GetHpBefore() || event.GetElapsedMs() >= 250 {
				t.Fatalf("眩晕期间应只产生敌人对玩家的有效伤害: %v", event)
			}
			hits[event.GetActorId()]++
		}
	}
	if skipped != 3 || hits["enemy-1"] != 2 || hits["enemy-2"] != 3 {
		t.Fatalf("跳过玩家动作阻断了其他单位: skipped=%d hits=%v", skipped, hits)
	}
	if battle.UnitResults()[0].GetHp() != 870 || battle.InputDone() {
		t.Fatalf("眩晕玩家应持续扣血且战斗未结束: %v", battle.UnitResults())
	}
	battle.AdvanceClock(249)
	if len(battle.StatusSnapshot()) != 1 {
		t.Fatal("玩家被跳过的动作不应提前扣除限时眩晕")
	}
	expired := battle.AdvanceClock(250)
	if len(battle.StatusSnapshot()) != 0 || len(expired) != 1 || expired[0].GetType() != pb.BattleEventType_BATTLE_EVENT_TYPE_STATUS_REMOVED ||
		expired[0].GetTargetId() != "player" || expired[0].GetElapsedMs() != 250 || expired[0].GetAction() != 0 {
		t.Fatalf("眩晕未按逻辑时间独立到期: %v", expired)
	}
	battle.AdvanceClock(300)
	start := len(events)
	action := act("player", "basic", 4, pb.BattleTeam_BATTLE_TEAM_ATTACKER)
	if battle.UnitResults()[1].GetHp() >= 1000 {
		t.Fatal("眩晕到期后玩家未恢复伤害")
	}
	for _, event := range events[start:] {
		if event.GetType() == pb.BattleEventType_BATTLE_EVENT_TYPE_SKILL_USED && event.GetActorId() == "player" {
			if event.GetAction() != action {
				t.Fatalf("眩晕到期后技能事件与回执动作编号不一致: ack=%d event=%v", action, event)
			}
			return
		}
	}
	t.Fatal("眩晕到期后缺少玩家技能事件")
}
