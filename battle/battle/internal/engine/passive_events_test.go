package engine

import (
	"slices"
	"testing"

	"github.com/gogu-x/gogs/battle/battle/internal/skill"
	"github.com/gogu-x/gogs/battle/battle/internal/trigger"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
)

// healthTestEffects 模拟直接修改血量但不发送战报的自定义效果。
type healthTestEffects struct {
	testEffects
	after int64
}

// Apply 只修改目标血量，验证触发与战报输出相互独立。
func (h healthTestEffects) Apply(ctx EffectApplyContext, _ EffectResolution) error {
	ctx.Target.SetHP(h.after)
	return nil
}

// TestHealthTriggersWithoutReport 验证不写战报也能按实际血量、暴击结果和正确顺序触发。
func TestHealthTriggersWithoutReport(t *testing.T) {
	const (
		damage = pb.EffectType_EFFECT_TYPE_DAMAGE
		heal   = pb.EffectType_EFFECT_TYPE_HEAL
	)
	for _, tc := range []struct {
		name     string
		kind     pb.EffectType
		after    int64
		critical bool
		amount   int64
		want     []EventKind
	}{
		{"普通受伤", damage, 20, false, 10, []EventKind{skill.EventKindDamaged}},
		{"暴击受伤", damage, 10, true, 20, []EventKind{skill.EventKindDamaged, skill.EventKindCritical}},
		{"普通伤害致死", damage, 0, false, 30, []EventKind{skill.EventKindDamaged, skill.EventKindDeath}},
		{"暴击致死", damage, 0, true, 30, []EventKind{skill.EventKindDamaged, skill.EventKindCritical, skill.EventKindDeath}},
		{"实际回血", heal, 40, false, 10, []EventKind{skill.EventKindHeal}},
		{"零治疗", heal, 30, false, 0, nil},
		{"零伤害暴击", damage, 30, true, 0, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := &unit{Config: UnitConfig{InstanceID: "source", Team: pb.BattleTeam_BATTLE_TEAM_ATTACKER}, HP: 100}
			target := &unit{Config: UnitConfig{InstanceID: "target", Team: pb.BattleTeam_BATTLE_TEAM_DEFENDER, MaxHP: 40}, HP: 30}
			b := newRuntime(Setup{})
			b.add(source)
			b.add(target)
			var got []EventKind
			var rules []SkillConfig
			for _, kind := range []EventKind{skill.EventKindDeath, skill.EventKindCritical, skill.EventKindDamaged, skill.EventKindHeal} {
				relation := skill.RelationEnemy
				if kind == skill.EventKindCritical {
					relation = skill.RelationSelf
				}
				rules = append(rules, SkillConfig{Triggers: []SkillTrigger{{
					ID: int32(kind), Condition: trigger.Rule{Event: kind, Relation: relation},
					Steps: []SkillStep{{ID: int32(kind), Handler: func(c skill.Context) {
						e := c.EventSnap()
						got = append(got, e.Kind)
						if e.Amount != tc.amount || e.Critical != tc.critical || e.Source != source.eventUnit() ||
							e.Target != target.eventUnit() || e.SkillID != "skill" || c.CurrentSkillID() != "skill" || e.StatusID != "" || e.TargetHP != tc.after || e.TargetMaxHP != 40 {
							t.Fatalf("事件数据异常 %+v", e)
						}
					}}}}}})
			}
			source.Config.Skills = NewSkillSet(SkillConfig{}, nil, rules)
			source.initSkillTriggers()
			b.StartSkills()
			hit := &strike{}
			b.applyResolution(source, target, SkillConfig{ID: "skill"},
				EffectResolution{Kind: tc.kind, Critical: tc.critical, Amount: 100},
				healthTestEffects{after: tc.after}, effectSource{hit: hit})
			if len(b.events) != 0 {
				t.Fatal("本用例的自定义效果不应写入战报")
			}
			if hit.damaged != (tc.after < 30) {
				t.Fatalf("有效命中判定错误 %+v", hit)
			}
			if !slices.Equal(got, tc.want) {
				t.Fatalf("触发顺序 %v，预期 %v", got, tc.want)
			}
		})
	}
}

// reportOnlyEffects 模拟只输出展示数据、没有实际扣血或治疗的效果。
type reportOnlyEffects struct{ testEffects }

// Apply 故意输出与目标生命值不一致的战报，验证它不会参与战斗判断。
func (reportOnlyEffects) Apply(ctx EffectApplyContext, result EffectResolution) error {
	ctx.Emit(pb.BattleEventType_BATTLE_EVENT_TYPE_DAMAGE, "", 100, 100, 0, result)
	ctx.Emit(pb.BattleEventType_BATTLE_EVENT_TYPE_HEAL, "", 100, 0, 100, result)
	return nil
}

// TestReportOnlyEffect 验证仅输出战报不会产生生命事件、有效命中或反击。
func TestReportOnlyEffect(t *testing.T) {
	b, err := NewBattle(testSetup())
	if err != nil {
		t.Fatal(err)
	}
	unexpected := func(ctx EventContext) { t.Fatalf("仅输出战报却触发了生命事件 %+v", ctx) }
	b.OnDamage(unexpected)
	b.OnHeal(unexpected)
	source, target := b.units[0], b.units[1]
	hit := &strike{blocked: true}
	b.applyResolution(source, target, *source.Config.Skills.Basic(),
		EffectResolution{Kind: pb.EffectType_EFFECT_TYPE_DAMAGE, Critical: true},
		reportOnlyEffects{}, effectSource{hit: hit})
	if len(b.events) != 2 || hit.damaged || target.counterReady || target.HP != 100 {
		t.Fatalf("展示数据改变了战斗结果，命中情况 %+v，目标生命 %d", hit, target.HP)
	}
}

// healthTestTicks 按测试指定的数值模拟一次持续伤害和治疗。
type healthTestTicks struct {
	testStatuses
	result StatusTickResult
}

// Tick 返回本次需要结算的持续效果。
func (ticks healthTestTicks) Tick(StatusInstance) StatusTickResult { return ticks.result }

// TestPeriodicHealthTriggers 验证周期效果只派发一次，保留来源，并排除溢出部分和属性变化。
func TestPeriodicHealthTriggers(t *testing.T) {
	b, err := NewBattle(testSetup())
	if err != nil {
		t.Fatal(err)
	}
	source, target := b.units[0], b.units[1]
	var got []EventContext
	record := func(ctx EventContext) { got = append(got, ctx) }
	b.OnDamage(record)
	b.OnHeal(record)
	config := source.Config
	config.MaxHP += 10
	grant := &pb.BattleGrant{GrantId: "gear", Effect: &pb.BattleGrant_EquipConfigId{EquipConfigId: 1}}
	if err := b.ApplyGrant(source.Config.InstanceID, grant, &config, nil); err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 || source.HP != 110 {
		t.Fatal("装备增加生命上限不应触发回血")
	}
	status := StatusInstance{SourceID: source.Config.InstanceID, SkillID: "skill", Config: StatusConfig{ID: "status"}}
	target.HP = 90
	b.setup.Strategies.Statuses = healthTestTicks{result: StatusTickResult{Heal: 60}}
	b.applyPeriodicStatus(target, status)
	b.applyPeriodicStatus(target, status)
	b.setup.Strategies.Statuses = healthTestTicks{result: StatusTickResult{Damage: 150}}
	b.applyPeriodicStatus(target, status)
	if len(got) != 2 || got[0].Kind != skill.EventKindHeal || got[0].Amount != 10 || got[0].TargetHP != 100 ||
		got[1].Kind != skill.EventKindDamaged || got[1].Amount != 100 || got[1].TargetHP != 0 {
		t.Fatalf("周期结算异常 %+v", got)
	}
	for _, ctx := range got {
		if ctx.Source != source.eventUnit() || ctx.Target != target.eventUnit() || ctx.SkillID != "skill" || ctx.StatusID != "status" {
			t.Fatalf("周期事件丢失来源 %+v", ctx)
		}
	}
}
