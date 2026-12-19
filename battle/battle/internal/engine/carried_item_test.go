package engine_test

import (
	"testing"

	"github.com/gogu-x/gogs/battle/battle/internal/battleconfig"
	"github.com/gogu-x/gogs/battle/battle/internal/engine"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
)

// TestCarriedItemControl 验证携带物共享技能，重连快照按战斗毫秒保留冷却终点。
func TestCarriedItemControl(t *testing.T) {
	basic := engine.SkillConfig{ID: "basic", TargetRule: pb.TargetRule_TARGET_RULE_ENEMY_SINGLE,
		Effects: []engine.EffectConfig{{Kind: pb.EffectType_EFFECT_TYPE_DAMAGE, CoefficientPermille: 1000}}}
	active := basic
	active.ID, active.CooldownMS = "gear", 3000
	actor := engine.UnitConfig{InstanceID: "player", Team: pb.BattleTeam_BATTLE_TEAM_ATTACKER, MaxHP: 1000,
		Attack: 10, Speed: 100, BasicSkill: basic, ActiveSkills: []engine.SkillConfig{active},
		CarriedItems: []*pb.BattleCarriedItem{{ConfigId: 1, Name: "剑", SkillId: "gear"}, {ConfigId: 5, Name: "佩"}}}
	enemy := engine.UnitConfig{InstanceID: "enemy", Team: pb.BattleTeam_BATTLE_TEAM_DEFENDER,
		MaxHP: 1000, Attack: 10, Speed: 100, BasicSkill: basic}
	b, err := engine.NewBattle(engine.Setup{BattleID: "equipment", Seed: 1, Rules: engine.Rules{ATBThreshold: 10000, MaxDurationMS: 5000},
		Strategies: battleconfig.DefaultStrategies(), Units: []engine.UnitConfig{actor, enemy}})
	if err != nil {
		t.Fatal(err)
	}
	for i, step := range []struct {
		at    int64
		skill string
		ready int64
	}{
		{0, "gear", 3000}, {100, "basic", 3000}, {200, "basic", 3000}, {3000, "gear", 6000},
	} {
		b.AdvanceClock(step.at)
		ack := b.ApplyInput(&pb.BattleInputReq{BattleId: b.ID(), UnitId: "player", SkillId: step.skill, Sequence: uint64(i + 1)}, actor.Team)
		if ack.GetCode() != pb_common.ErrCode_OK {
			t.Fatalf("出招失败: %v", ack)
		}
		ctl := b.Controls()[0]
		if ctl.GetSkillReadyMs()["gear"] != step.ready || len(ctl.GetCarriedItems()) != 2 ||
			ctl.CarriedItems[0].GetSkillId() != "gear" || ctl.CarriedItems[1].GetSkillId() != "" {
			t.Fatalf("第 %d 次出手后的装备快照有误: %v", i+1, ctl)
		}
	}
}
