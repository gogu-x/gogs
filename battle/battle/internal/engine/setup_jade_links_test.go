package engine

import (
	"github.com/gogu-x/gogs/battle/battle/internal/skill"
	"github.com/gogu-x/gogs/def"
	"github.com/gogu-x/gogs/glconf"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
	"testing"
)

// jadeMoreEnemies 给转移和弹射测试追加多个耐打目标。
func jadeMoreEnemies(setup *Setup) {
	for i, id := range []string{"b", "c", "d"} {
		enemy := setup.Units[1]
		enemy.Position, enemy.InstanceID = int32(i+1), id
		setup.Units = append(setup.Units, enemy)
	}
}

// TestJadeConfiguredSource 只调整触发表的来源，让穿杨改为强化月轮，原合刃恢复基础倍率。
func TestJadeConfiguredSource(t *testing.T) {
	setup := jadeTestSetup(t)
	pierce := make(map[int32]bool)
	for _, cfg := range glconf.GetAllBattleSkillCfg() {
		if cfg.SkillID == def.PassivePierce {
			for _, id := range cfg.TriggerIDs {
				pierce[id] = true
			}
		}
	}
	rules := glconf.GetAllBattleSkillTriggerCfg()
	for i, rule := range rules {
		if pierce[rule.CfgID] {
			updated := *rule
			updated.SourceSkillIDs = []int32{def.PassiveMoon}
			rules[i] = &updated
		}
	}
	if err := glconf.SetBattleSkillRulesForTest(rules, glconf.GetAllBattleSkillConditionCfg(), glconf.GetAllBattleSkillEffectCfg()); err != nil {
		t.Fatal(err)
	}
	jadeEquip(t, &setup.Units[0], def.PassivePartnerShot, def.PassivePierce, def.PassiveMoon)
	b := startEventBattle(t, setup)
	eventAction(t, b, 0, "hero", "basic")
	eventAction(t, b, 100, "hero", "basic")
	if got := jadeEventAmount(eventAction(t, b, 200, "hero", "basic"), def.PassivePartnerShot); got != 80 {
		t.Fatalf("穿杨已移出合刃联动，合刃伤害应为 80，实际 %d", got)
	}
	if got := jadeEventAmount(eventAction(t, b, 300, "hero", "basic"), def.PassiveMoon); got != 125 {
		t.Fatalf("月轮应使用穿杨倍率，伤害应为 125，实际 %d", got)
	}
}

// TestJadeTransferOnDeath 验证提前死亡触发吞星与燎原，火焰第二次死亡不继续传播。
func TestJadeTransferOnDeath(t *testing.T) {
	t.Run("吞星", func(t *testing.T) {
		setup := jadeTestSetup(t, 1120, 1239)
		jadeMoreEnemies(&setup)
		setup.Units[1].MaxHP = 300
		b := startEventBattle(t, setup)
		eventAction(t, b, 0, "hero", "basic")
		eventAction(t, b, 100, "hero", "basic")
		if e := eventAction(t, b, 200, "hero", "basic"); jadeEventAmount(e, 1120) != 46 || b.UnitResults()[2].GetHp() != 4954 {
			t.Fatal(e, b.UnitResults())
		}
		if e := b.AdvanceClock(3000); jadeEventAmount(e, 1120) != 0 {
			t.Fatal(e)
		}
	})
	t.Run("燎原", func(t *testing.T) {
		setup := jadeTestSetup(t, 1110, 1219)
		jadeMoreEnemies(&setup)
		setup.Units[1].MaxHP = 200
		setup.Units[2].MaxHP = 20
		b := startEventBattle(t, setup)
		eventAction(t, b, 0, "hero", "spell")
		eventAction(t, b, 100, "hero", "basic")
		events := b.AdvanceClock(4100)
		if jadeEventAmount(events, 1110) != 160 || b.UnitResults()[3].GetHp() != 4860 || b.UnitResults()[4].GetHp() != 5000 {
			t.Fatal(events, b.UnitResults())
		}
	})
}

// TestJadeSingleAndPartyHealing 验证单人回血、持续恢复、队友溢出护盾与治疗联动。
func TestJadeSingleAndPartyHealing(t *testing.T) {
	t.Run("单人引泉和花雨恢复三次", func(t *testing.T) {
		b := startEventBattle(t, jadeTestSetup(t, 1108, 1216, 1104, 1208))
		eventAction(t, b, 0, "enemy", "basic")
		for i := int64(0); i < 5; i++ {
			eventAction(t, b, i*100, "hero", "basic")
		}
		if b.Controls()[0].GetSpeed() != 118 || b.Controls()[0].GetAttack() != 132 || b.UnitResults()[0].GetHp() != 960 {
			t.Fatal(b.UnitResults(), b.Controls())
		}
		if e := b.AdvanceClock(3400); jadeEventAmount(e, 1216) != 39 || b.Controls()[0].GetSpeed() != 100 {
			t.Fatal(e, b.Controls())
		}
	})
	t.Run("溢出护盾与留锋只取实回", func(t *testing.T) {
		setup := jadeTestSetup(t, 1105)
		jadeTeammate(t, &setup, 1112, 1224, 2104)
		setup.Units[1].Attack = 30
		b := startEventBattle(t, setup)
		eventAction(t, b, 0, "enemy", "basic")
		for i := int64(0); i < 4; i++ {
			eventAction(t, b, i*100, "hero", "basic")
		}
		if e := eventAction(t, b, 400, "hero", "basic"); jadeEventAmount(e, 2104) != 5 {
			t.Fatal(e)
		}
		eventAction(t, b, 400, "enemy", "basic")
		if b.UnitResults()[0].GetHp() != 1000 {
			t.Fatal(b.UnitResults())
		}
	})
	t.Run("直接群疗分春和净化各只结算一次", func(t *testing.T) {
		setup := jadeTestSetup(t, 1118, 2101, 2102)
		jadeTeammate(t, &setup)
		silence := StatusConfig{ID: "silence", Kind: pb.StatusType_STATUS_TYPE_SILENCE, DurationMS: 5000}
		setup.Units[1].Skills = setup.Units[1].Skills.WithActive([]SkillConfig{{ID: "seal", TargetRule: pb.TargetRule_TARGET_RULE_ENEMY_SINGLE,
			Triggers: commandTriggers(skill.EventActiveCommand,
				EffectConfig{Kind: pb.EffectType_EFFECT_TYPE_DAMAGE, Flat: 100},
				EffectConfig{Kind: pb.EffectType_EFFECT_TYPE_APPLY_STATUS, Status: &silence, StatusID: silence.ID})}})
		other := damageCommand("other")
		setup.Units[0].Skills = setup.Units[0].Skills.WithActive(append(setup.Units[0].Skills.Active(), other))
		b := startEventBattle(t, setup)
		eventAction(t, b, 0, "enemy", "basic")
		eventAction(t, b, 50, "ally", "spell")
		b.AdvanceClock(100)
		ack := b.ApplyInput(&pb.BattleInputReq{BattleId: b.ID(), UnitId: "enemy", SkillId: "seal", TargetId: "ally", Sequence: 101}, pb.BattleTeam_BATTLE_TEAM_DEFENDER)
		if ack.GetCode() != pb_common.ErrCode_OK {
			t.Fatal(ack)
		}
		b.Flush()
		events := eventAction(t, b, 200, "hero", "other")
		if jadeEventAmount(events, 1118) != 108 || jadeEventAmount(events, 2101) != 21 || len(b.StatusSnapshot()) != 0 {
			t.Fatal(events, b.StatusSnapshot())
		}
		eventAction(t, b, 250, "ally", "heal")
	})
}

// TestJadeDefaultsAndProtection 验证反震上限、多人合刃窗口和单人天机保留机会。
func TestJadeDefaultsAndProtection(t *testing.T) {
	t.Run("反震", func(t *testing.T) {
		b := startEventBattle(t, jadeTestSetup(t, 1103, 1206))
		eventAction(t, b, 0, "enemy", "heavy")
		if e := b.AdvanceClock(1500); jadeEventAmount(e, 1206) != 48 || b.UnitResults()[0].GetHp() != 760 {
			t.Fatal(e)
		}
	})
	t.Run("双人合刃窗口含边界", func(t *testing.T) {
		setup := jadeTestSetup(t, 1102, 1204)
		jadeMoreEnemies(&setup)
		jadeTeammate(t, &setup)
		b := startEventBattle(t, setup)
		eventAction(t, b, 0, "ally", "basic")
		if e := eventAction(t, b, 1500, "hero", "basic"); jadeEventAmount(e, 1102) != 80 || jadeEventAmount(e, 1204) != 110 {
			t.Fatal(e)
		}
		if e := eventAction(t, b, 5000, "hero", "basic"); jadeEventAmount(e, 1102) != 0 {
			t.Fatal(e)
		}
	})
	t.Run("天机无冷却时保留", func(t *testing.T) {
		b := startEventBattle(t, jadeTestSetup(t, 1119, 1238))
		eventAction(t, b, 0, "hero", "spell")
		eventAction(t, b, 6000, "hero", "spell")
		eventAction(t, b, 7000, "hero", "heal")
		if got := b.Controls()[0].GetSkillReadyMs()["spell"]; got != 10000 {
			t.Fatalf("天机应缩短两秒，实际到期 %d", got)
		}
	})
}

// TestJadeAbyssBoundaries 验证印记独立时钟、同目标多段命中和队友中途退场的破界条件。
func TestJadeAbyssBoundaries(t *testing.T) {
	t.Run("冷却结束主动技不开标", func(t *testing.T) {
		b := startEventBattle(t, jadeTestSetup(t, 1120))
		eventAction(t, b, 0, "hero", "basic")
		if e := b.AdvanceClock(3000); jadeEventAmount(e, 1120) != 12 {
			t.Fatal(e)
		}
		eventAction(t, b, 5900, "hero", "basic")
		eventAction(t, b, 6000, "hero", "spell")
		if len(b.StatusSnapshot()) != 0 {
			t.Fatal("冷却到期的主动技不应建立印记")
		}
		eventAction(t, b, 6001, "hero", "basic")
		if e := b.AdvanceClock(9001); jadeEventAmount(e, 1120) != 12 {
			t.Fatal(e)
		}
	})
	t.Run("多段全额记录但只算一次命中", func(t *testing.T) {
		setup := jadeTestSetup(t, 1120, 1240)
		var hits []EffectConfig
		for range 5 {
			hits = append(hits, EffectConfig{Kind: pb.EffectType_EFFECT_TYPE_DAMAGE, Flat: 400})
		}
		setup.Units[0].Skills.Basic().Triggers = commandTriggers(skill.EventBasicCommand, hits...)
		b := startEventBattle(t, setup)
		eventAction(t, b, 0, "hero", "basic")
		if e := b.AdvanceClock(3000); jadeEventAmount(e, 1120) != 180 {
			t.Fatal(e)
		}
	})
	t.Run("双人破界达标后队友阵亡", func(t *testing.T) {
		setup := jadeTestSetup(t, 1120, 1240)
		jadeTeammate(t, &setup)
		setup.Units[2].Attack = 2020
		setup.Units[1].Attack = 1020
		b := startEventBattle(t, setup)
		eventAction(t, b, 0, "hero", "basic")
		eventAction(t, b, 100, "ally", "basic")
		b.AdvanceClock(200)
		ack := b.ApplyInput(&pb.BattleInputReq{BattleId: b.ID(), UnitId: "enemy", SkillId: "basic", TargetId: "ally", Sequence: 1}, pb.BattleTeam_BATTLE_TEAM_DEFENDER)
		if ack.GetCode() != pb_common.ErrCode_OK || b.UnitResults()[2].GetAlive() {
			t.Fatal(ack, b.UnitResults())
		}
		if e := b.AdvanceClock(3000); jadeEventAmount(e, 1120) != 252 {
			t.Fatal(e)
		}
	})
}

// TestJadeElementPrerequisites 验证自己双核、队友双核分别判断，满血不消耗治疗联动冷却。
func TestJadeElementPrerequisites(t *testing.T) {
	t.Run("自己双核不能触发队友联动", func(t *testing.T) {
		b := startEventBattle(t, jadeTestSetup(t, 1001, 1002, 2106, 2107, 2108))
		eventAction(t, b, 0, "enemy", "basic")
		for i := int64(0); i < 5; i++ {
			events := eventAction(t, b, i*100, "hero", "basic")
			if jadeEventAmount(events, 2108) != 0 || b.Controls()[0].GetDefense() != 20 || (i != 2 && jadeEventAmount(events, 1002) != 0) {
				t.Fatal(events)
			}
		}
	})
	t.Run("队友冰爆不会替代自身的冰爆和天雷", func(t *testing.T) {
		setup := jadeTestSetup(t, 2105, 2106, 2108, 1003, 1004, 1011, 1012)
		jadeTeammate(t, &setup, 1001)
		b := startEventBattle(t, setup)
		eventAction(t, b, 0, "enemy", "basic")
		for i := int64(0); i < 3; i++ {
			eventAction(t, b, i*100, "ally", "basic")
			eventAction(t, b, i*100, "hero", "basic")
		}
		if b.UnitResults()[0].GetHp() != 900 || len(b.StatusSnapshot()) != 0 {
			t.Fatal(b.UnitResults(), b.StatusSnapshot())
		}
	})
	t.Run("全队满血后下一次联动无需等待冷却", func(t *testing.T) {
		setup := jadeTestSetup(t, 1001, 2105)
		jadeTeammate(t, &setup, 1002, 2108)
		b := startEventBattle(t, setup)
		for i := int64(0); i < 3; i++ {
			eventAction(t, b, i*100, "hero", "basic")
			eventAction(t, b, i*100, "ally", "basic")
		}
		eventAction(t, b, 300, "enemy", "basic")
		for i := int64(4); i < 7; i++ {
			eventAction(t, b, i*100, "hero", "basic")
			eventAction(t, b, i*100, "ally", "basic")
		}
		if b.UnitResults()[0].GetHp() != 1000 {
			t.Fatal(b.UnitResults())
		}
	})
}
