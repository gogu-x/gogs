package engine

import (
	"math"
	"testing"

	"github.com/gogu-x/gogs/battle/battle/internal/skill"
	"github.com/gogu-x/gogs/def"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
)

// TestSettlementDamageSources 验证各类伤害按同一次序结算增伤、护盾、实际损血和吸血，并保留来源差异。
func TestSettlementDamageSources(t *testing.T) {
	const damage = pb.EffectType_EFFECT_TYPE_DAMAGE
	for _, test := range []struct {
		name     string
		apply    func(*Battle, *unit, *unit, StatusInstance)
		skill    string
		effect   pb.EffectType
		periodic bool
	}{
		{"原技能", func(b *Battle, actor, target *unit, _ StatusInstance) {
			b.applyResolution(actor, target, SkillConfig{ID: "basic"}, EffectResolution{Kind: damage, Amount: 20}, testEffects{}, effectSource{hit: &strike{}})
		}, "basic", damage, false},
		{"追加伤害", func(b *Battle, actor, target *unit, _ StatusInstance) {
			b.dealDamage(actor, target, def.PassiveSwordShadow, 20, false, nil)
		}, "", damage, false},
		{"普通周期", func(b *Battle, _, target *unit, status StatusInstance) {
			b.settlePeriodic(target, status, StatusTickResult{Damage: 20})
		}, "spell", pb.EffectType_EFFECT_TYPE_UNSPECIFIED, true},
		{"技能周期", func(b *Battle, actor, target *unit, status StatusInstance) {
			status.SkillID = ""
			status.Config.phase = &PassiveAura{owner: actor, id: status.PassiveID, AuraInfo: skill.AuraInfo{Value: 1000}}
			b.applyPeriodicStatus(target, status)
		}, "", damage, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			setup := testSetup()
			setup.Units[0].DamageModifiers = DamageModifiers{Boss: 500, Lifesteal: 500}
			setup.Units[1].Boss = true
			b, err := NewBattle(setup)
			if err != nil {
				t.Fatal(err)
			}
			actor, target := b.units[0], b.units[1]
			actor.HP = 50
			b.applyShield(target, target, def.PassiveHeartGuard, 15, 1000)
			b.Flush()
			status := StatusInstance{
				Config:   StatusConfig{ID: "burn", Kind: pb.StatusType_STATUS_TYPE_DOT, IntervalMS: 1000},
				SourceID: actor.Config.InstanceID, SkillID: "spell", PassiveID: def.PassiveIgnite, InstanceID: 8, Version: 3, ExpireMs: 3000,
			}
			test.apply(b, actor, target, status)
			events := b.Flush()
			if len(events) != 3 || events[0].GetType() != pb.BattleEventType_BATTLE_EVENT_TYPE_STATUS_REMOVED ||
				events[1].GetType() != pb.BattleEventType_BATTLE_EVENT_TYPE_DAMAGE || events[1].GetAmount() != 15 ||
				events[2].GetType() != pb.BattleEventType_BATTLE_EVENT_TYPE_HEAL || events[2].GetAmount() != 7 ||
				target.HP != 85 || actor.HP != 57 {
				t.Fatalf("结算次序或数值错误 %v", events)
			}
			report := events[1]
			if report.GetActorId() != actor.Config.InstanceID || report.GetSkillId() != test.skill || report.GetEffectType() != test.effect {
				t.Fatalf("伤害来源错误 %v", report)
			}
			if test.periodic && (report.GetStatusId() != "burn" || report.GetStatusInstanceId() != 8 || report.GetStatusVersion() != 3 ||
				report.GetPassiveId() != def.PassiveIgnite || len(report.GetTriggeredPassiveIds()) != 0) {
				t.Fatalf("周期状态来源错误或重复提示 %v", report)
			}
		})
	}
}

// TestSettlementDeferredDamage 验证暂缓扣血不再扣除后来获得的护盾，后续普通伤害仍可消耗护盾。
func TestSettlementDeferredDamage(t *testing.T) {
	b, err := NewBattle(testSetup())
	if err != nil {
		t.Fatal(err)
	}
	actor, target := b.units[0], b.units[1]
	b.applyShield(target, target, def.PassiveHeartGuard, 20, 1000)
	status := StatusInstance{SourceID: target.Config.InstanceID, PassiveID: def.PassiveDeferWound,
		Config: StatusConfig{ID: "wound", Kind: pb.StatusType_STATUS_TYPE_DOT, phase: &PassiveAura{AuraInfo: skill.AuraInfo{Wound: &DeferredDamage{}}}}}
	b.dealDamage(target, target, status.PassiveID, 15, false, &status)
	b.dealDamage(actor, target, def.PassiveSwordShadow, 20, false, nil)
	if target.HP != 85 || target.aura(def.PassiveHeartGuard, nil) != nil {
		t.Fatalf("暂缓伤害重复扣盾，目标生命 %d，状态 %v", target.HP, target.Statuses)
	}
}

// TestSettlementPeriodicWithoutActor 验证来源离场后仍按实例记账，同一跳的治疗不会复活刚阵亡的单位。
func TestSettlementPeriodicWithoutActor(t *testing.T) {
	b, err := NewBattle(testSetup())
	if err != nil {
		t.Fatal(err)
	}
	b.OnDamage(func(EventContext) { t.Fatal("缺少来源时不应触发伤害联动") })
	target := b.units[1]
	b.Flush()
	status := StatusInstance{SourceID: "left", SkillID: "spell", Config: StatusConfig{ID: "burn"}}
	b.settlePeriodic(target, status, StatusTickResult{Damage: 120, Heal: 40})
	events := b.Flush()
	if target.alive() || len(events) != 1 || events[0].GetActorId() != "left" || events[0].GetAmount() != 100 {
		t.Fatalf("来源离场后的周期结算错误 %v", events)
	}
}

// TestSettlementLargeHeal 验证治疗量接近整数上限时按缺失生命截断，战报和监听者均收到实际值。
func TestSettlementLargeHeal(t *testing.T) {
	b, err := NewBattle(testSetup())
	if err != nil {
		t.Fatal(err)
	}
	actor := b.units[0]
	actor.HP = 95
	var healed int64
	b.OnHeal(func(ctx EventContext) { healed += ctx.Amount })
	b.Flush()
	amount := b.heal(actor, actor, 0, math.MaxInt64, false, nil)
	events := b.Flush()
	if amount != 5 || actor.HP != 100 || healed != 5 || len(events) != 1 || events[0].GetAmount() != 5 {
		t.Fatalf("治疗溢出或重复通知 %d %d %v", amount, healed, events)
	}
}
