package battleconfig

import (
	"slices"
	"testing"

	"github.com/gogu-x/gogs/battle/battle/internal/engine"
	"github.com/gogu-x/gogs/glconf"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
)

const (
	eventSelf = int32(pb.TargetRule_TARGET_RULE_SELF)
	eventFoe  = int32(pb.TargetRule_TARGET_RULE_ENEMY_SINGLE)
)

// eventPassiveSetup 将临时事件被动与指定的冰雷被动一起编译，默认双方普攻各造成 100 点伤害。
func eventPassiveSetup(t *testing.T, cfg glconf.BattlePassiveCfg, cores ...int32) engine.Setup {
	t.Helper()
	installPassiveEffects(t)
	cfg.CfgID, cfg.TriggerMode = 2001, glconf.PassiveTriggerEvent
	if err := glconf.SetBattlePassiveCfgForTest(append(glconf.GetAllBattlePassiveCfg(), &cfg)); err != nil {
		t.Fatal(err)
	}
	charges, synergies, err := NewDefault().buildRolePassives(&pb.Role{RoleId: "hero", PassiveIds: append(cores, cfg.CfgID)})
	if err != nil {
		t.Fatal(err)
	}
	hot := engine.StatusConfig{ID: "hot", Kind: pb.StatusType_STATUS_TYPE_HOT, DurationMS: 4000, IntervalMS: 1000, Potency: 60}
	enemy := engine.UnitConfig{
		InstanceID: "enemy", Team: pb.BattleTeam_BATTLE_TEAM_DEFENDER, MaxHP: 1000, Attack: 120, Defense: 20, Speed: 100,
		BasicSkill: engine.SkillConfig{ID: "basic", TargetRule: pb.TargetRule_TARGET_RULE_ENEMY_SINGLE,
			Effects: []engine.EffectConfig{{Kind: pb.EffectType_EFFECT_TYPE_DAMAGE, CoefficientPermille: 1000}}},
		ActiveSkills: []engine.SkillConfig{
			{ID: "heal", TargetRule: pb.TargetRule_TARGET_RULE_SELF, Effects: []engine.EffectConfig{{Kind: pb.EffectType_EFFECT_TYPE_HEAL, Flat: 60}}},
			{ID: "renew", TargetRule: pb.TargetRule_TARGET_RULE_SELF, Effects: []engine.EffectConfig{{Kind: pb.EffectType_EFFECT_TYPE_APPLY_STATUS, Status: &hot}}},
		},
	}
	hero := enemy
	hero.InstanceID, hero.Team = "hero", pb.BattleTeam_BATTLE_TEAM_ATTACKER
	hero.PassiveCharges, hero.PassiveSynergies = charges, synergies
	return engine.Setup{BattleID: "events", Rules: engine.Rules{ATBThreshold: 10000}, Strategies: DefaultStrategies(), Units: []engine.UnitConfig{hero, enemy}}
}

// startEventBattle 使用已编译的配置创建战斗。
func startEventBattle(t *testing.T, setup engine.Setup) *engine.Battle {
	t.Helper()
	b, err := engine.NewBattle(setup)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// eventAction 提交指定时刻的动作，返回本次动作及其派生效果的事件。
func eventAction(t *testing.T, b *engine.Battle, at int64, actor, skill string) []*pb.BattleEvent {
	t.Helper()
	b.AdvanceClock(at)
	team := pb.BattleTeam_BATTLE_TEAM_ATTACKER
	if actor == "enemy" {
		team = pb.BattleTeam_BATTLE_TEAM_DEFENDER
	}
	ack := b.ApplyInput(&pb.BattleInputReq{BattleId: b.ID(), UnitId: actor, SkillId: skill, Sequence: uint64(at + 1)}, team)
	if ack.GetCode() != pb_common.ErrCode_OK {
		t.Fatal(ack)
	}
	return b.Flush()
}

// TestEventPassiveEnemyHealing 验证敌方直接和周期回血取实际增量，满血时既不回血也不刷新攻击增益。
func TestEventPassiveEnemyHealing(t *testing.T) {
	for _, skill := range []string{"heal", "renew"} {
		t.Run(skill, func(t *testing.T) {
			b := startEventBattle(t, eventPassiveSetup(t, glconf.BattlePassiveCfg{
				TriggerEvent: glconf.PassiveEventHeal, TriggerRelation: glconf.PassiveRelationEnemy,
				HealBasis: glconf.PassiveHealEventAmount, HealCoefficientPermille: 500, TargetRule: eventSelf,
				StatusID: 5, StatusTargetRule: eventSelf,
			}))
			eventAction(t, b, 0, "hero", "basic")
			eventAction(t, b, 0, "enemy", "basic")
			if skill == "renew" {
				eventAction(t, b, 100, "enemy", skill)
			}
			// 敌方缺 100 点生命，三次各尝试治疗 60，实际依次恢复 60、40、0。
			for i, want := range []int64{930, 950, 950} {
				if skill == "renew" {
					b.AdvanceClock(100 + int64(i+1)*1000)
				} else {
					eventAction(t, b, int64(i+1)*100, "enemy", skill)
				}
				var version uint64
				for _, s := range b.StatusSnapshot() {
					if s.GetUnitId() == "hero" && s.GetStatusId() == "5" {
						version = s.GetVersion()
					}
				}
				if b.UnitResults()[0].GetHp() != want || b.Controls()[0].GetAttack() != 132 || version != uint64(min(i+1, 2)) {
					t.Fatalf("第 %d 次治疗后生命、攻击或增益版本异常，实际 %v %v %v", i+1, b.UnitResults(), b.Controls(), b.StatusSnapshot())
				}
			}
		})
	}
}

// TestEventPassiveHealChain 验证同编号被动由双方分别响应一次，下一次独立治疗可以重新触发。
func TestEventPassiveHealChain(t *testing.T) {
	setup := eventPassiveSetup(t, glconf.BattlePassiveCfg{
		TriggerEvent: glconf.PassiveEventHeal, TriggerRelation: glconf.PassiveRelationEnemy,
		HealBasis: glconf.PassiveHealEventAmount, HealCoefficientPermille: 500, TargetRule: eventSelf,
	})
	setup.Units[1].PassiveSynergies = slices.Clone(setup.Units[0].PassiveSynergies)
	b := startEventBattle(t, setup)
	for _, at := range []int64{0, 100} {
		eventAction(t, b, at, "hero", "basic")
		eventAction(t, b, at, "enemy", "basic")
	}
	for _, at := range []int64{200, 300} {
		var amounts []int64
		for _, e := range eventAction(t, b, at, "enemy", "heal") {
			if e.GetType() == pb.BattleEventType_BATTLE_EVENT_TYPE_HEAL {
				amounts = append(amounts, e.GetAmount())
			}
		}
		if !slices.Equal(amounts, []int64{60, 30, 15}) {
			t.Fatalf("互相回血应在双方各响应一次后结束，实际 %v", amounts)
		}
	}
	if units := b.UnitResults(); units[0].GetHp() != 860 || units[1].GetHp() != 950 {
		t.Fatal(units)
	}
}

// TestEventPassiveConditions 验证各事件的判定对象、计数、冷却及来源过滤。
func TestEventPassiveConditions(t *testing.T) {
	t.Run("受伤回血按自身生命上限并遵守冷却边界", func(t *testing.T) {
		b := startEventBattle(t, eventPassiveSetup(t, glconf.BattlePassiveCfg{
			TriggerEvent: glconf.PassiveEventDamaged, TriggerRelation: glconf.PassiveRelationSelf, TriggerCooldownMS: 200,
			HealBasis: glconf.PassiveHealMaxHP, HealCoefficientPermille: 30, TargetRule: eventSelf,
		}))
		for i, hp := range []int64{930, 830, 760} {
			eventAction(t, b, int64(i)*100, "enemy", "basic")
			if got := b.UnitResults()[0].GetHp(); got != hp {
				t.Fatalf("第 %d 次受伤后生命 %d，预期 %d", i+1, got, hp)
			}
		}
	})
	t.Run("群攻每次行动只计一次并在第二次攻击后追击", func(t *testing.T) {
		setup := eventPassiveSetup(t, glconf.BattlePassiveCfg{
			TriggerEvent: glconf.PassiveEventAttack, TriggerRelation: glconf.PassiveRelationSelf, TriggerEveryN: 2,
			DamageCoefficientPermille: 500, TargetRule: eventFoe,
		})
		setup.Units[0].BasicSkill.TargetRule = pb.TargetRule_TARGET_RULE_ENEMY_ALL
		back := setup.Units[1]
		back.InstanceID, back.Position = "back", 2
		setup.Units = append(setup.Units, back)
		b := startEventBattle(t, setup)
		for i, want := range [][]int64{{100, 100}, {100, 100, 50}} {
			var got []int64
			for _, e := range eventAction(t, b, int64(i)*100, "hero", "basic") {
				if e.GetType() == pb.BattleEventType_BATTLE_EVENT_TYPE_DAMAGE {
					got = append(got, e.GetAmount())
				}
			}
			if !slices.Equal(got, want) {
				t.Fatalf("第 %d 次群攻伤害 %v，预期 %v", i+1, got, want)
			}
		}
	})
	t.Run("仅自身暴击时按实际伤害回血", func(t *testing.T) {
		setup := eventPassiveSetup(t, glconf.BattlePassiveCfg{
			TriggerEvent: glconf.PassiveEventCritical, TriggerRelation: glconf.PassiveRelationSelf, TriggerChancePermille: 1000,
			HealBasis: glconf.PassiveHealEventAmount, HealCoefficientPermille: 250, TargetRule: eventSelf,
		})
		for _, tc := range []struct{ chance, hp int64 }{{0, 900}, {1000, 850}} {
			setup.Rules.CritChancePermille, setup.Rules.CritMultiplierPermille = tc.chance, 2000
			b := startEventBattle(t, setup)
			eventAction(t, b, 0, "enemy", "basic")
			eventAction(t, b, 0, "hero", "basic")
			if got := b.UnitResults()[0].GetHp(); got != tc.hp {
				t.Fatalf("暴击率 %d‰ 时生命 %d，预期 %d", tc.chance, got, tc.hp)
			}
		}
	})
	t.Run("敌方死亡按致命一击实际扣血结算", func(t *testing.T) {
		setup := eventPassiveSetup(t, glconf.BattlePassiveCfg{
			TriggerEvent: glconf.PassiveEventDeath, TriggerRelation: glconf.PassiveRelationEnemy,
			HealBasis: glconf.PassiveHealEventAmount, HealCoefficientPermille: 500, TargetRule: eventSelf,
		})
		setup.Units[1].MaxHP = 30
		b := startEventBattle(t, setup)
		eventAction(t, b, 0, "enemy", "basic")
		eventAction(t, b, 0, "hero", "basic")
		if !b.InputDone() || b.UnitResults()[0].GetHp() != 915 {
			t.Fatal(b.UnitResults())
		}
	})
	t.Run("其他友方获得和刷新状态都触发", func(t *testing.T) {
		setup := eventPassiveSetup(t, glconf.BattlePassiveCfg{
			TriggerEvent: glconf.PassiveEventStatusApplied, TriggerRelation: glconf.PassiveRelationAlly,
			DamageCoefficientPermille: 500, TargetRule: eventFoe,
		})
		ally := setup.Units[1]
		ally.InstanceID, ally.Team, ally.Position = "ally", pb.BattleTeam_BATTLE_TEAM_ATTACKER, 2
		setup.Units = append(setup.Units, ally)
		b := startEventBattle(t, setup)
		for i, actor := range []string{"hero", "ally", "ally"} {
			eventAction(t, b, int64(i)*100, actor, "renew")
			if got := b.UnitResults()[1].GetHp(); got != 1000-int64(i)*50 {
				t.Fatalf("%s 获得状态后敌方生命异常 %d", actor, got)
			}
		}
	})
	t.Run("只监听天雷完成", func(t *testing.T) {
		b := startEventBattle(t, eventPassiveSetup(t, glconf.BattlePassiveCfg{
			TriggerEvent: glconf.PassiveEventPassive, TriggerRelation: glconf.PassiveRelationSelf, SourcePassiveIDs: []int32{1002},
			StatusID: 5, StatusTargetRule: eventSelf,
		}, 1001, 1002))
		for _, at := range []int64{0, 100, 200} {
			eventAction(t, b, at, "hero", "basic")
		}
		if statuses := b.StatusSnapshot(); len(statuses) != 1 || statuses[0].GetVersion() != 1 || b.UnitResults()[1].GetHp() != 400 {
			t.Fatal(statuses, b.UnitResults())
		}
	})
	t.Run("冰爆和天雷合计完成两次触发一次", func(t *testing.T) {
		b := startEventBattle(t, eventPassiveSetup(t, glconf.BattlePassiveCfg{
			TriggerEvent: glconf.PassiveEventPassive, TriggerRelation: glconf.PassiveRelationSelf,
			SourcePassiveIDs: []int32{1001, 1002}, TriggerEveryN: 2, DamageCoefficientPermille: 500, TargetRule: eventFoe,
		}, 1001, 1002))
		eventAction(t, b, 0, "hero", "basic")
		eventAction(t, b, 100, "hero", "basic")
		var hits []int64
		for _, e := range eventAction(t, b, 200, "hero", "basic") {
			if e.GetType() == pb.BattleEventType_BATTLE_EVENT_TYPE_DAMAGE {
				hits = append(hits, e.GetAmount())
			}
		}
		if !slices.Equal(hits, []int64{100, 150, 150, 50}) {
			t.Fatalf("应在两个核心均结算后追击一次，实际 %v", hits)
		}
	})
	t.Run("自身死亡仍能对存活敌人反击一次", func(t *testing.T) {
		setup := eventPassiveSetup(t, glconf.BattlePassiveCfg{
			TriggerEvent: glconf.PassiveEventDeath, TriggerRelation: glconf.PassiveRelationSelf,
			DamageCoefficientPermille: 500, TargetRule: eventFoe,
		})
		setup.Units[0].MaxHP = 30
		b := startEventBattle(t, setup)
		eventAction(t, b, 0, "enemy", "basic")
		if units := b.UnitResults(); !b.InputDone() || units[0].GetHp() != 0 || units[1].GetHp() != 950 {
			t.Fatalf("阵亡者应反击 50 点伤害，实际 %v", units)
		}
	})
	t.Run("冰爆遭反伤致死后不再发动天雷", func(t *testing.T) {
		setup := eventPassiveSetup(t, glconf.BattlePassiveCfg{
			TriggerEvent: glconf.PassiveEventDamaged, TriggerRelation: glconf.PassiveRelationSelf,
			DamageCoefficientPermille: 500, TargetRule: eventFoe,
		}, 1001, 1002)
		// 敌方每次受伤反击 50 点，三次普攻后角色还剩 50 点，冰爆触发第四次反击。
		setup.Units[1].PassiveSynergies, setup.Units[0].PassiveSynergies = setup.Units[0].PassiveSynergies, nil
		setup.Units[0].MaxHP = 200
		b := startEventBattle(t, setup)
		eventAction(t, b, 0, "hero", "basic")
		eventAction(t, b, 100, "hero", "basic")
		for _, e := range eventAction(t, b, 200, "hero", "basic") {
			if e.GetEffectType() == pb.EffectType_EFFECT_TYPE_THUNDER {
				t.Fatalf("冰爆遭反伤致死后仍发动天雷 %v", e)
			}
		}
		if units := b.UnitResults(); !b.InputDone() || units[0].GetHp() != 0 || units[1].GetHp() != 550 {
			t.Fatalf("敌方只应受到三次普攻和一次冰爆，实际 %v", units)
		}
	})
}

// TestEventPassiveStatusEntry 验证入场名单完整后才派发初始状态，并在状态联动致死时立即判胜。
func TestEventPassiveStatusEntry(t *testing.T) {
	for _, at := range []string{"初始成员", "战中增援", "战中发放"} {
		t.Run(at, func(t *testing.T) {
			setup := eventPassiveSetup(t, glconf.BattlePassiveCfg{
				TriggerEvent: glconf.PassiveEventStatusApplied, TriggerRelation: glconf.PassiveRelationAlly,
				DamageCoefficientPermille: 1000, TargetRule: eventFoe,
			})
			setup.Units[1].MaxHP = 90
			ally := setup.Units[0]
			ally.InstanceID, ally.Position = "ally", 2
			ally.PassiveSynergies = nil
			status := engine.StatusConfig{ID: "5", Kind: pb.StatusType_STATUS_TYPE_ATTRIBUTE_MODIFIER, DurationMS: 2000}
			var b *engine.Battle
			switch at {
			case "初始成员":
				// 首名角色带状态，后加入的初始成员携带监听被动。
				ally.PassiveSynergies, setup.Units[0].PassiveSynergies = setup.Units[0].PassiveSynergies, nil
				setup.Units[0].InitialStatus = []engine.StatusConfig{status}
				var err error
				b, err = engine.PrepareBattle(setup)
				if err != nil {
					t.Fatal(err)
				}
				if err := b.AddAttacker(ally, false); err != nil {
					t.Fatal(err)
				}
				b.StartPassives()
			case "战中增援":
				b = startEventBattle(t, setup)
				ally.InitialStatus = []engine.StatusConfig{status}
				if err := b.AddAttacker(ally, true); err != nil {
					t.Fatal(err)
				}
			case "战中发放":
				setup.Units = append(setup.Units, ally)
				b = startEventBattle(t, setup)
				grant := &pb.BattleGrant{GrantId: "reward", Effect: &pb.BattleGrant_StatusConfigId{StatusConfigId: 5}}
				if err := b.ApplyGrant("ally", grant, nil, &status); err != nil {
					t.Fatal(err)
				}
			}
			if !b.InputDone() || b.UnitResults()[1].GetHp() != 0 {
				t.Fatal("状态联动致死后应立即结束战斗")
			}
			result, err := b.Finalize()
			if err != nil || result.Outcome != pb.BattleOutcome_BATTLE_OUTCOME_ATTACKER_WIN || result.ElapsedMs != 0 {
				t.Fatalf("状态触发后的结算不正确 %v %v", result, err)
			}
		})
	}
}
