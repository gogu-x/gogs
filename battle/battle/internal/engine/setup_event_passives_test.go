package engine

import (
	"github.com/gogu-x/gogs/battle/battle/internal/skill"
	"github.com/gogu-x/gogs/glconf"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
	"slices"
	"testing"
)

const (
	eventSkillID  = 2001
	eventSelf     = int32(pb.TargetRule_TARGET_RULE_SELF)
	eventFoe      = int32(pb.TargetRule_TARGET_RULE_ENEMY_SINGLE)
	healFromEvent = 1 // 本次事件实际增减的生命
	healFromMaxHP = 2 // 持有者的生命上限
)

// eventSkill 为临时事件技能分别提供触发条件和按序执行的效果。
type eventSkill struct {
	Event      EventType
	Relation   EventRelation
	Sources    []int32
	CooldownMS int32
	Conditions []glconf.BattleSkillConditionCfg
	Effects    []glconf.BattleSkillEffectCfg
	Order      []int // 效果的执行顺序，元素为 Effects 下标，为空时按声明顺序。
}

// eventPassiveSetup 将临时事件技能与指定的冰雷技能一起编译，默认双方普攻各造成 100 点伤害。
func eventPassiveSetup(t *testing.T, cfg eventSkill, cores ...int32) Setup {
	t.Helper()
	installPassiveEffects(t)
	rule := &glconf.BattleSkillTriggerCfg{
		CfgID: eventSkillID * 10, EventType: int32(cfg.Event), Relation: int32(cfg.Relation),
		SourceSkillIDs: cfg.Sources, Priority: 100, CooldownPolicy: int32(skill.CooldownMatch),
	}
	cfgSkill := &glconf.BattleSkillCfg{
		CfgID: eventSkillID, SkillID: eventSkillID, SkillType: glconf.SkillPassive, CastRule: "passive", CooldownMS: cfg.CooldownMS,
		TriggerIDs: []int32{rule.CfgID},
	}
	if err := glconf.SetBattleSkillCfgForTest(append(glconf.GetAllBattleSkillCfg(), cfgSkill)); err != nil {
		t.Fatal(err)
	}
	conditions := glconf.GetAllBattleSkillConditionCfg()
	for i, row := range cfg.Conditions {
		row.CfgID = eventSkillID*1000 + int32(i+1)
		if row.GroupID == 0 {
			row.GroupID = 1
		}
		rule.ConditionIDs = append(rule.ConditionIDs, row.CfgID)
		conditions = append(conditions, &row)
	}
	effects := glconf.GetAllBattleSkillEffectCfg()
	for i, row := range cfg.Effects {
		row.CfgID = eventSkillID*100 + int32(i+1)
		rule.EffectIDs = append(rule.EffectIDs, row.CfgID)
		effects = append(effects, &row)
	}
	// Order 指定时按下标重排执行顺序，用来验证顺序只由引用列表决定。
	if len(cfg.Order) > 0 {
		ordered := make([]int32, len(cfg.Order))
		for i, index := range cfg.Order {
			ordered[i] = rule.EffectIDs[index]
		}
		rule.EffectIDs = ordered
	}
	if err := glconf.SetBattleSkillRulesForTest(append(glconf.GetAllBattleSkillTriggerCfg(), rule),
		conditions, effects); err != nil {
		t.Fatal(err)
	}
	triggered, err := NewCompiler().buildTriggeredSkills(skillRole(append(cores, cfgSkill.CfgID)...))
	if err != nil {
		t.Fatal(err)
	}
	hot := StatusConfig{ID: "hot", Kind: pb.StatusType_STATUS_TYPE_HOT, DurationMS: 4000, IntervalMS: 1000, Potency: 60}
	enemy := UnitConfig{
		InstanceID: "enemy", Team: pb.BattleTeam_BATTLE_TEAM_DEFENDER, MaxHP: 1000, Attack: 120, Defense: 20, Speed: 100,
		Skills: NewSkillSet(damageCommand("basic"), []SkillConfig{
			{ID: "heal", TargetRule: pb.TargetRule_TARGET_RULE_SELF, Triggers: commandTriggers(skill.EventActiveCommand, EffectConfig{Kind: pb.EffectType_EFFECT_TYPE_HEAL, Flat: 60})},
			{ID: "renew", TargetRule: pb.TargetRule_TARGET_RULE_SELF, Triggers: commandTriggers(skill.EventActiveCommand, EffectConfig{Kind: pb.EffectType_EFFECT_TYPE_APPLY_STATUS, Status: &hot})},
		}, nil),
	}
	hero := enemy
	hero.InstanceID, hero.Team = "hero", pb.BattleTeam_BATTLE_TEAM_ATTACKER
	hero.Skills = hero.Skills.WithTriggered(triggered)
	return Setup{BattleID: "events", Rules: Rules{ATBThreshold: 10000}, Strategies: DefaultStrategies(), Units: []UnitConfig{hero, enemy}}
}

// startEventBattle 使用已编译的配置创建战斗。
func startEventBattle(t *testing.T, setup Setup) *Battle {
	t.Helper()
	b, err := NewBattle(setup)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// eventAction 提交指定时刻的动作，返回本次动作及其派生效果的事件。
func eventAction(t *testing.T, b *Battle, at int64, actor, skill string) []*pb.BattleEvent {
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
	for _, skillID := range []string{"heal", "renew"} {
		t.Run(skillID, func(t *testing.T) {
			b := startEventBattle(t, eventPassiveSetup(t, eventSkill{
				Event: skill.EventAfterHeal, Relation: skill.RelationEnemy,
				Effects: []glconf.BattleSkillEffectCfg{
					{EffectType: int32(skill.EffectHeal), ValueBasis: healFromEvent, Coefficient: 500, TargetRule: eventSelf},
					{EffectType: int32(skill.EffectStatus), StatusID: 5, TargetRule: eventSelf, StatusTargetRule: eventSelf},
				},
			}))
			eventAction(t, b, 0, "hero", "basic")
			eventAction(t, b, 0, "enemy", "basic")
			if skillID == "renew" {
				eventAction(t, b, 100, "enemy", skillID)
			}
			// 敌方缺 100 点生命，三次各尝试治疗 60，实际依次恢复 60、40、0。
			for i, want := range []int64{930, 950, 950} {
				if skillID == "renew" {
					b.AdvanceClock(100 + int64(i+1)*1000)
				} else {
					eventAction(t, b, int64(i+1)*100, "enemy", skillID)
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

// TestEventSkillEffectOrder 验证触发后按效果顺序结算，多个效果共用一次触发提示。
func TestEventSkillEffectOrder(t *testing.T) {
	setup := eventPassiveSetup(t, eventSkill{
		Event: skill.EventAfterAttack, Relation: skill.RelationSelf,
		Effects: []glconf.BattleSkillEffectCfg{
			{EffectType: int32(skill.EffectDamage), Coefficient: 500, TargetRule: eventFoe},
			{EffectType: int32(skill.EffectStatus), StatusID: 5, TargetRule: eventSelf, StatusTargetRule: eventSelf},
		},
		Order: []int{1, 0},
	})
	var reports []*pb.BattleEvent
	for _, e := range eventAction(t, startEventBattle(t, setup), 0, "hero", "basic") {
		if e.GetPassiveId() == eventSkillID {
			reports = append(reports, e)
		}
	}
	// 状态先加 12 点攻击，随后追击造成 (120 + 12 - 20) × 50% = 56 点伤害。
	if len(reports) != 2 || reports[0].GetType() != pb.BattleEventType_BATTLE_EVENT_TYPE_STATUS_APPLIED ||
		reports[1].GetType() != pb.BattleEventType_BATTLE_EVENT_TYPE_DAMAGE || reports[1].GetAmount() != 56 ||
		!slices.Equal(reports[0].GetTriggeredPassiveIds(), []int32{eventSkillID}) || len(reports[1].GetTriggeredPassiveIds()) != 0 {
		t.Fatalf("状态与追击的顺序、伤害或触发提示错误 %v", reports)
	}
}

// TestEventPassiveHealChain 验证同编号被动由双方分别响应一次，下一次独立治疗可以重新触发。
func TestEventPassiveHealChain(t *testing.T) {
	setup := eventPassiveSetup(t, eventSkill{
		Event: skill.EventAfterHeal, Relation: skill.RelationEnemy,
		Effects: []glconf.BattleSkillEffectCfg{
			{EffectType: int32(skill.EffectHeal), ValueBasis: healFromEvent, Coefficient: 500, TargetRule: eventSelf},
		},
	})
	setup.Units[1].Skills = setup.Units[1].Skills.WithTriggered(slices.Clone(setup.Units[0].Skills.Triggered()))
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
	t.Run("多组条件共享攻击计数且同时满足只追击一次", func(t *testing.T) {
		b := startEventBattle(t, eventPassiveSetup(t, eventSkill{
			Event: skill.EventAfterAttack, Relation: skill.RelationSelf,
			Conditions: []glconf.BattleSkillConditionCfg{
				{GroupID: 1, ConditionType: int32(skill.ConditionEvery), Value: 2},
				{GroupID: 2, ConditionType: int32(skill.ConditionEvery), Value: 3},
			},
			Effects: []glconf.BattleSkillEffectCfg{
				{EffectType: int32(skill.EffectDamage), Coefficient: 500, TargetRule: eventFoe},
			},
		}))
		for i, want := range []int64{0, 50, 50, 50, 0, 50} {
			var damage int64
			for _, e := range eventAction(t, b, int64(i)*100, "hero", "basic") {
				if e.GetPassiveId() == eventSkillID {
					damage += e.GetAmount()
				}
			}
			if damage != want {
				t.Fatalf("第 %d 次攻击追击伤害 %d，期望 %d", i+1, damage, want)
			}
		}
	})
	t.Run("受伤回血按自身生命上限并遵守冷却边界", func(t *testing.T) {
		b := startEventBattle(t, eventPassiveSetup(t, eventSkill{
			Event: skill.EventAfterDamage, Relation: skill.RelationSelf, CooldownMS: 200,
			Effects: []glconf.BattleSkillEffectCfg{
				{EffectType: int32(skill.EffectHeal), ValueBasis: healFromMaxHP, Coefficient: 30, TargetRule: eventSelf},
			},
		}))
		for i, hp := range []int64{930, 830, 760} {
			eventAction(t, b, int64(i)*100, "enemy", "basic")
			if got := b.UnitResults()[0].GetHp(); got != hp {
				t.Fatalf("第 %d 次受伤后生命 %d，预期 %d", i+1, got, hp)
			}
		}
	})
	t.Run("群攻每次行动只计一次并在第二次攻击后追击", func(t *testing.T) {
		setup := eventPassiveSetup(t, eventSkill{
			Event: skill.EventAfterAttack, Relation: skill.RelationSelf,
			Conditions: []glconf.BattleSkillConditionCfg{{ConditionType: int32(skill.ConditionEvery), Value: 2}},
			Effects: []glconf.BattleSkillEffectCfg{
				{EffectType: int32(skill.EffectDamage), Coefficient: 500, TargetRule: eventFoe},
			},
		})
		setup.Units[0].Skills.Basic().TargetRule = pb.TargetRule_TARGET_RULE_ENEMY_ALL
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
		setup := eventPassiveSetup(t, eventSkill{
			Event: skill.EventAfterCritical, Relation: skill.RelationSelf,
			Conditions: []glconf.BattleSkillConditionCfg{{ConditionType: int32(skill.ConditionChance), Value: 1000}},
			Effects: []glconf.BattleSkillEffectCfg{
				{EffectType: int32(skill.EffectHeal), ValueBasis: healFromEvent, Coefficient: 250, TargetRule: eventSelf},
			},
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
		setup := eventPassiveSetup(t, eventSkill{
			Event: skill.EventAfterDeath, Relation: skill.RelationEnemy,
			Effects: []glconf.BattleSkillEffectCfg{
				{EffectType: int32(skill.EffectHeal), ValueBasis: healFromEvent, Coefficient: 500, TargetRule: eventSelf},
			},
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
		setup := eventPassiveSetup(t, eventSkill{
			Event: skill.EventAfterStatus, Relation: skill.RelationAlly,
			Effects: []glconf.BattleSkillEffectCfg{
				{EffectType: int32(skill.EffectDamage), Coefficient: 500, TargetRule: eventFoe},
			},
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
		b := startEventBattle(t, eventPassiveSetup(t, eventSkill{
			Event: skill.EventAfterCoreTrigger, Relation: skill.RelationSelf, Sources: []int32{1002},
			Effects: []glconf.BattleSkillEffectCfg{
				{EffectType: int32(skill.EffectStatus), StatusID: 5, TargetRule: eventSelf, StatusTargetRule: eventSelf},
			},
		}, 1001, 1002))
		for _, at := range []int64{0, 100, 200} {
			eventAction(t, b, at, "hero", "basic")
		}
		if statuses := b.StatusSnapshot(); len(statuses) != 1 || statuses[0].GetVersion() != 1 || b.UnitResults()[1].GetHp() != 400 {
			t.Fatal(statuses, b.UnitResults())
		}
	})
	t.Run("冰爆和天雷合计完成两次触发一次", func(t *testing.T) {
		b := startEventBattle(t, eventPassiveSetup(t, eventSkill{
			Event: skill.EventAfterCoreTrigger, Relation: skill.RelationSelf, Sources: []int32{1001, 1002},
			Conditions: []glconf.BattleSkillConditionCfg{{ConditionType: int32(skill.ConditionEvery), Value: 2}},
			Effects: []glconf.BattleSkillEffectCfg{
				{EffectType: int32(skill.EffectDamage), Coefficient: 500, TargetRule: eventFoe},
			},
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
		setup := eventPassiveSetup(t, eventSkill{
			Event: skill.EventAfterDeath, Relation: skill.RelationSelf,
			Effects: []glconf.BattleSkillEffectCfg{
				{EffectType: int32(skill.EffectDamage), Coefficient: 500, TargetRule: eventFoe},
			},
		})
		setup.Units[0].MaxHP = 30
		b := startEventBattle(t, setup)
		eventAction(t, b, 0, "enemy", "basic")
		if units := b.UnitResults(); !b.InputDone() || units[0].GetHp() != 0 || units[1].GetHp() != 950 {
			t.Fatalf("阵亡者应反击 50 点伤害，实际 %v", units)
		}
	})
	t.Run("冰爆遭反伤致死后不再发动天雷", func(t *testing.T) {
		setup := eventPassiveSetup(t, eventSkill{
			Event: skill.EventAfterDamage, Relation: skill.RelationSelf,
			Effects: []glconf.BattleSkillEffectCfg{
				{EffectType: int32(skill.EffectDamage), Coefficient: 500, TargetRule: eventFoe},
			},
		})
		// 敌方每次受伤反击 50 点，三次普攻后角色还剩 50 点，冰爆触发第四次反击。
		cores, err := NewCompiler().buildTriggeredSkills(skillRole(1001, 1002))
		if err != nil {
			t.Fatal(err)
		}
		setup.Units[1].Skills = setup.Units[1].Skills.WithTriggered(setup.Units[0].Skills.Triggered())
		setup.Units[0].Skills = setup.Units[0].Skills.WithTriggered(cores)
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
			setup := eventPassiveSetup(t, eventSkill{
				Event: skill.EventAfterStatus, Relation: skill.RelationAlly,
				Effects: []glconf.BattleSkillEffectCfg{
					{EffectType: int32(skill.EffectDamage), Coefficient: 1000, TargetRule: eventFoe},
				},
			})
			setup.Units[1].MaxHP = 90
			ally := setup.Units[0]
			ally.InstanceID, ally.Position = "ally", 2
			ally.Skills = ally.Skills.WithTriggered(nil)
			status := StatusConfig{ID: "5", Kind: pb.StatusType_STATUS_TYPE_ATTRIBUTE_MODIFIER, DurationMS: 2000}
			var b *Battle
			switch at {
			case "初始成员":
				// 首名角色带状态，后加入的初始成员携带监听被动。
				ally.Skills = ally.Skills.WithTriggered(setup.Units[0].Skills.Triggered())
				setup.Units[0].Skills = setup.Units[0].Skills.WithTriggered(nil)
				setup.Units[0].InitialStatus = []StatusConfig{status}
				var err error
				b, err = PrepareBattle(setup)
				if err != nil {
					t.Fatal(err)
				}
				if err := b.AddAttacker(ally, false); err != nil {
					t.Fatal(err)
				}
				b.StartSkills()
			case "战中增援":
				b = startEventBattle(t, setup)
				ally.InitialStatus = []StatusConfig{status}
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
