package internal

import (
	"slices"
	"testing"

	"github.com/gogu-x/gogs/battle/battle/internal/battleconfig"
	"github.com/gogu-x/gogs/battle/battle/internal/engine"
	"github.com/gogu-x/gogs/battle/battle/internal/trigger"
	"github.com/gogu-x/gogs/battle/battle/internal/trigger/event"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
)

// TestLiveDamageHandlers 验证掉落按扣血瞬间判定，死亡和掉落记录只在当前批次有效。
func TestLiveDamageHandlers(t *testing.T) {
	for _, mode := range []pb.BattleType{pb.BattleType_BATTLE_TYPE_TOWER, pb.BattleType_BATTLE_TYPE_BOSS} {
		t.Run(mode.String(), func(t *testing.T) {
			basic := engine.SkillConfig{ID: "basic", TargetRule: pb.TargetRule_TARGET_RULE_ENEMY_SINGLE,
				Effects: []engine.EffectConfig{{Kind: pb.EffectType_EFFECT_TYPE_DAMAGE, CoefficientPermille: 1000}}}
			// 目标受伤后立即回满，以区分扣血后的血量和整批结算后的血量。
			recoverHP := engine.PassiveConfig{ID: 1, Condition: trigger.Rule{Event: event.Damaged, Relation: event.Self},
				Handler: engine.PassiveHandler{Trigger: func(_ engine.PassiveConfig, ctx engine.PassiveContext) {
					ctx.Apply(pb.TargetRule_TARGET_RULE_SELF, engine.EffectConfig{Kind: pb.EffectType_EFFECT_TYPE_HEAL, Flat: 25})
				}}}
			b, err := engine.PrepareBattle(engine.Setup{
				BattleID: "live", BattleType: mode, Rules: engine.Rules{ATBThreshold: 100}, Strategies: battleconfig.DefaultStrategies(),
				Units: []engine.UnitConfig{
					{InstanceID: "hero", Team: pb.BattleTeam_BATTLE_TEAM_ATTACKER, MaxHP: 100, Attack: 25, Speed: 100, BasicSkill: basic},
					{InstanceID: "enemy", Team: pb.BattleTeam_BATTLE_TEAM_DEFENDER, MaxHP: 100, Attack: 100, Speed: 100, BasicSkill: basic,
						PassiveSynergies: []engine.PassiveConfig{recoverHP}},
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			a := NewBattleActor(Params{Battle: b, Request: &pb.StartBattleReq{BattleType: mode}})
			a.live = &liveBattle{}
			a.registerDamageHandlers()
			b.StartPassives()
			b.ApplyInput(&pb.BattleInputReq{BattleId: b.ID(), UnitId: "hero", SkillId: basic.ID, Sequence: 1}, pb.BattleTeam_BATTLE_TEAM_ATTACKER)
			if b.UnitResults()[1].GetHp() != 100 {
				t.Fatal("目标没有在受伤后回满生命")
			}
			var want []string
			if mode == pb.BattleType_BATTLE_TYPE_TOWER {
				want = []string{"hero"}
			}
			if !slices.Equal(a.live.dropCandidates, want) || len(a.live.deaths) != 0 {
				t.Fatalf("首次命中记录错误 %+v", a.live)
			}
			// 不提供任何战报，仍需处理完当前批次。
			a.pushLiveEvents(nil)
			b.ApplyInput(&pb.BattleInputReq{BattleId: b.ID(), UnitId: "enemy", SkillId: basic.ID, Sequence: 1}, pb.BattleTeam_BATTLE_TEAM_DEFENDER)
			if !slices.Equal(a.live.deaths, []string{"hero"}) || len(a.live.dropCandidates) != 0 {
				t.Fatalf("致死命中记录错误 %+v", a.live)
			}
			a.pushLiveEvents(nil)
			if len(a.live.deaths) != 0 {
				t.Fatal("批末未清除死亡记录")
			}
		})
	}
}
