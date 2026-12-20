package battleconfig

import (
	"testing"

	"github.com/gogu-x/gogs/battle/battle/internal/engine"
	"github.com/gogu-x/gogs/glconf"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
)

// jadeTestSetup 使用真实词条表及默认战斗策略，构造单次普攻一百点的战场。
func jadeTestSetup(t *testing.T, ids ...int32) engine.Setup {
	t.Helper()
	rows := jadeSourceRows(t)
	installPassiveEffects(t)
	if err := glconf.SetBattlePassiveCfgForTest(rows); err != nil {
		t.Fatal(err)
	}
	basic := engine.SkillConfig{ID: "basic", TargetRule: pb.TargetRule_TARGET_RULE_ENEMY_SINGLE, Effects: []engine.EffectConfig{{Kind: pb.EffectType_EFFECT_TYPE_DAMAGE, CoefficientPermille: 1000}}}
	spell := basic
	spell.ID = "spell"
	spell.CooldownMS = 6000
	heal := engine.SkillConfig{ID: "heal", CooldownMS: 5000, TargetRule: pb.TargetRule_TARGET_RULE_SELF, Effects: []engine.EffectConfig{{Kind: pb.EffectType_EFFECT_TYPE_HEAL, Flat: 60}}}
	heavy := basic
	heavy.ID = "heavy"
	heavy.WindupMS = 1500
	heavy.Effects = []engine.EffectConfig{{Kind: pb.EffectType_EFFECT_TYPE_DAMAGE, Flat: 300}}
	hero := engine.UnitConfig{InstanceID: "hero", Team: pb.BattleTeam_BATTLE_TEAM_ATTACKER, MaxHP: 1000, Attack: 120, Defense: 20, Speed: 100, BasicSkill: basic, GuardEnabled: true, ActiveSkills: []engine.SkillConfig{spell, heal, heavy}}
	foe := hero
	foe.InstanceID, foe.Team = "enemy", pb.BattleTeam_BATTLE_TEAM_DEFENDER
	foe.MaxHP = 5000
	jadeEquip(t, &hero, ids...)
	return engine.Setup{BattleID: "jades", Rules: engine.Rules{ATBThreshold: 10000, CritMultiplierPermille: 1500}, Strategies: DefaultStrategies(), Units: []engine.UnitConfig{hero, foe}}
}

// jadeEquip 按通用被动编号设置本次试验的角色携带效果。
func jadeEquip(t *testing.T, u *engine.UnitConfig, ids ...int32) {
	t.Helper()
	charges, synergies, err := NewDefault().buildRolePassives(&pb.Role{RoleId: u.InstanceID, PassiveIds: ids})
	if err != nil {
		t.Fatal(err)
	}
	u.PassiveCharges, u.PassiveSynergies = charges, synergies
}

// jadeTeammate 创建独立的队友角色，供站位与协作判定使用。
func jadeTeammate(t *testing.T, setup *engine.Setup, ids ...int32) {
	t.Helper()
	ally := setup.Units[0]
	ally.InstanceID, ally.Position = "ally", 2
	jadeEquip(t, &ally, ids...)
	setup.Units = append(setup.Units, ally)
}

// jadeEventAmount 汇总指定被动在一批伤害或治疗战报中的实际数值。
func jadeEventAmount(events []*pb.BattleEvent, id int32) int64 {
	var total int64
	for _, e := range events {
		if e.GetPassiveId() == id {
			total += e.GetAmount()
		}
	}
	return total
}

// TestJadeBasicChains 验证普攻连续计数、非暴击保底、分支追击和攻防差倍率。
func TestJadeBasicChains(t *testing.T) {
	b := startEventBattle(t, jadeTestSetup(t, 1101, 1201, 1102, 1203, 1105, 1210, 1116, 1231, 2109))
	for i := int64(0); i < 4; i++ {
		events := eventAction(t, b, i*100, "hero", "basic")
		if i == 2 && jadeEventAmount(events, 1102) != 125 {
			t.Fatalf("单人穿杨未触发 %v", events)
		}
		if i == 3 {
			if b.Controls()[1].GetDefense() != 6 || jadeEventAmount(events, 1210) != 75 || jadeEventAmount(events, 1116) != 102 || jadeEventAmount(events, 1231) != 74 || jadeEventAmount(events, 2109) != 62 {
				t.Fatalf("第四次攻击分支错误 %v", events)
			}
			if !events[2].GetCritical() || events[2].GetAmount() != 150 {
				t.Fatalf("未获得必暴 %v", events)
			}
		}
	}
	b.AdvanceClock(2300)
	if b.Controls()[1].GetDefense() != 20 {
		t.Fatal("裂甲应按时消失")
	}
}

// TestJadePoisonAndBurn 验证中毒刷新不推迟首跳，毒爆、灼烧、熔心不重复积攒。
func TestJadePoisonAndBurn(t *testing.T) {
	t.Run("满层中毒减疗并保留首次跳伤", func(t *testing.T) {
		b := startEventBattle(t, jadeTestSetup(t, 1115, 1229, 2112))
		for i := int64(0); i < 4; i++ {
			eventAction(t, b, i*100, "hero", "basic")
		}
		eventAction(t, b, 400, "enemy", "heal")
		if b.UnitResults()[1].GetHp() != 4639 {
			t.Fatal(b.UnitResults())
		}
		out := b.AdvanceClock(4400)
		if jadeEventAmount(out, 1115) != 192 || jadeEventAmount(out, 2112) != 60 {
			t.Fatal(out)
		}
	})
	t.Run("消耗满层后不再跳伤", func(t *testing.T) {
		b := startEventBattle(t, jadeTestSetup(t, 1115, 1230))
		for i := int64(0); i < 4; i++ {
			eventAction(t, b, i*100, "hero", "basic")
		}
		if events := eventAction(t, b, 400, "hero", "basic"); jadeEventAmount(events, 1230) != 150 {
			t.Fatal(events)
		}
		if events := b.AdvanceClock(5000); jadeEventAmount(events, 1115) != 0 {
			t.Fatal(events)
		}
	})
	t.Run("引爆剩余三跳并追加伤害", func(t *testing.T) {
		b := startEventBattle(t, jadeTestSetup(t, 1110, 1220))
		eventAction(t, b, 0, "hero", "spell")
		if e := b.AdvanceClock(1000); jadeEventAmount(e, 1110) != 35 {
			t.Fatal(e)
		}
		if e := eventAction(t, b, 1100, "hero", "basic"); jadeEventAmount(e, 1220) != 165 {
			t.Fatal(e)
		}
		if e := b.AdvanceClock(5000); jadeEventAmount(e, 1110) != 0 {
			t.Fatal(e)
		}
	})
}

// TestJadeMarkAndDelay 验证只记录直接伤害，固定分摊延后扣血的尾数与总量。
func TestJadeMarkAndDelay(t *testing.T) {
	t.Run("记录排除额外伤害", func(t *testing.T) {
		b := startEventBattle(t, jadeTestSetup(t, 1120, 1102, 1203))
		for i := int64(0); i < 3; i++ {
			eventAction(t, b, i*100, "hero", "basic")
		}
		if events := b.AdvanceClock(3000); jadeEventAmount(events, 1120) != 36 {
			t.Fatal(events)
		}
	})
	t.Run("镇岳和钟鸣", func(t *testing.T) {
		setup := jadeTestSetup(t, 1113, 1226)
		setup.Units[1].Attack = 220
		b := startEventBattle(t, setup)
		eventAction(t, b, 0, "enemy", "basic")
		if b.UnitResults()[0].GetHp() != 880 {
			t.Fatal(b.UnitResults())
		}
		events := b.AdvanceClock(4000)
		if jadeEventAmount(events, 1113) != 80 || jadeEventAmount(events, 1226) != 32 || b.UnitResults()[0].GetHp() != 800 {
			t.Fatal(events)
		}
	})
	t.Run("化劫按直接治疗生效", func(t *testing.T) {
		setup := jadeTestSetup(t, 1113, 1225, 2110)
		setup.Units[1].Attack = 220
		b := startEventBattle(t, setup)
		eventAction(t, b, 0, "enemy", "basic")
		eventAction(t, b, 100, "hero", "heal")
		events := b.AdvanceClock(4000)
		if jadeEventAmount(events, 1113) != 60 || jadeEventAmount(events, 2110) != 30 {
			t.Fatal(events)
		}
	})
}

// TestJadeGuardAndRescue 验证盾完全吸收也能格挡、反击，且同队触发续脉只结算一次。
func TestJadeGuardAndRescue(t *testing.T) {
	t.Run("护盾和格挡", func(t *testing.T) {
		setup := jadeTestSetup(t, 1103, 1205, 1106, 1211, 2113)
		jadeTeammate(t, &setup, 2103)
		b := startEventBattle(t, setup)
		eventAction(t, b, 0, "enemy", "heavy")
		eventAction(t, b, 800, "hero", "guard")
		b.AdvanceClock(1500)
		if b.UnitResults()[0].GetHp() != 1000 || !b.UnitResults()[0].GetCounterReady() || b.Controls()[0].GetDefense() != 32 {
			t.Fatal(b.UnitResults(), b.Controls())
		}
		if e := eventAction(t, b, 1600, "hero", "basic"); jadeEventAmount(e, 2113) != 65 {
			t.Fatal(e)
		}
		if e := eventAction(t, b, 1600, "ally", "basic"); e[2].GetAmount() != 140 {
			t.Fatal(e)
		}
	})
	t.Run("续脉和护元", func(t *testing.T) {
		setup := jadeTestSetup(t, 1111, 1221)
		jadeTeammate(t, &setup, 1111)
		setup.Units[1].Attack = 720
		b := startEventBattle(t, setup)
		if e := eventAction(t, b, 0, "enemy", "basic"); jadeEventAmount(e, 1111) != 120 || b.UnitResults()[0].GetHp() != 420 {
			t.Fatal(e)
		}
		eventAction(t, b, 100, "enemy", "heavy")
		if e := b.AdvanceClock(1600); jadeEventAmount(e, 1111) != 0 || b.UnitResults()[0].GetHp() != 180 {
			t.Fatal(e, b.UnitResults())
		}
	})
}

// TestJadeSkillWindows 验证不同主动技能配对、冷却缩减、解控及群体联动。
func TestJadeSkillWindows(t *testing.T) {
	t.Run("和鸣和天机", func(t *testing.T) {
		b := startEventBattle(t, jadeTestSetup(t, 1118, 1236, 1119, 1237))
		eventAction(t, b, 0, "enemy", "basic")
		eventAction(t, b, 100, "hero", "spell")
		if events := eventAction(t, b, 2100, "hero", "heal"); jadeEventAmount(events, 1118) != 40 || b.Controls()[0].GetSkillReadyMs()["spell"] != 3600 {
			t.Fatal(events, b.Controls())
		}
		if events := eventAction(t, b, 3600, "hero", "spell"); jadeEventAmount(events, 1236) != 60 {
			t.Fatal(events)
		}
	})
	t.Run("掠影和避尘", func(t *testing.T) {
		setup := jadeTestSetup(t, 1114)
		jadeEquip(t, &setup.Units[1], 1117, 1233)
		b := startEventBattle(t, setup)
		eventAction(t, b, 0, "hero", "spell")
		if b.Controls()[1].GetSpeed() != 118 {
			t.Fatal(b.Controls())
		}
		eventAction(t, b, 100, "enemy", "heal")
		b.AdvanceClock(2000)
		if b.Controls()[1].GetSpeed() != 100 {
			t.Fatal(b.Controls())
		}
	})
	t.Run("队友冰爆后引雷春雷", func(t *testing.T) {
		setup := jadeTestSetup(t, 1001, 2107)
		jadeTeammate(t, &setup, 1002, 2106, 2108)
		b := startEventBattle(t, setup)
		eventAction(t, b, 0, "enemy", "basic")
		for i := int64(0); i < 2; i++ {
			eventAction(t, b, i*100, "ally", "basic")
		}
		for i := int64(0); i < 3; i++ {
			if events := eventAction(t, b, 200+i*100, "hero", "basic"); jadeEventAmount(events, 1002) != 0 {
				t.Fatal("引雷不得直接引爆")
			}
		}
		if events := eventAction(t, b, 500, "ally", "basic"); jadeEventAmount(events, 1002) != 150 || jadeEventAmount(events, 2108) != 78 || b.Controls()[0].GetDefense() != 32 {
			t.Fatal(events)
		}
	})
}

// TestJadeCriticalHealingGift 验证实回54点时留锋追加27点，回血与其他追加伤害不影响普攻次数。
func TestJadeCriticalHealingGift(t *testing.T) {
	setup := jadeTestSetup(t, 1105)
	jadeTeammate(t, &setup, 1112, 2104)
	b := startEventBattle(t, setup)
	eventAction(t, b, 0, "enemy", "basic")
	for i := int64(0); i < 3; i++ {
		eventAction(t, b, i*100, "hero", "basic")
	}
	if e := eventAction(t, b, 300, "hero", "basic"); jadeEventAmount(e, 1112) != 54 || jadeEventAmount(e, 2104) != 0 {
		t.Fatal(e)
	}
	if e := eventAction(t, b, 400, "hero", "basic"); jadeEventAmount(e, 2104) != 27 {
		t.Fatal(e)
	}
}
