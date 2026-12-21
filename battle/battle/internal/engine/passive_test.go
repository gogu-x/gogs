package engine_test

import (
	"github.com/gogu-x/gogs/battle/battle/internal/skill"
	"slices"
	"testing"

	"github.com/gogu-x/gogs/battle/battle/internal/engine"
	"github.com/gogu-x/gogs/battle/battle/internal/trigger"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
)

// coreConditions 为核心联动设置来源，按需要编译一组附加条件。
func coreConditions(t *testing.T, sources []int32, conditions ...trigger.Condition) engine.TriggerRule {
	t.Helper()
	rule := trigger.Rule{Event: skill.EventKindPassive, Relation: skill.RelationSelf, SourceSkillIDs: sources, UseCoreCount: true}
	if len(conditions) > 0 {
		if err := rule.AddGroup(conditions...); err != nil {
			t.Fatal(err)
		}
	}
	return rule
}

// coreRule 用独立的事件条件和统一动作处理器构造一条测试规则。
func coreRule(id int32, timing engine.EventType, effect engine.EffectType, rule engine.TriggerRule, step engine.SkillStep, params map[skill.ParamKey]int64) engine.SkillTrigger {
	step.ID = id
	step.Action = engine.LookupAction(effect)
	step.Config = &engine.ActionConfig{Params: params}
	return engine.SkillTrigger{ID: id, Event: timing, Condition: rule, Steps: []engine.SkillStep{step}}
}

// newPassiveTestBattle 组装使用真实效果处理器的双单位战斗，允许单独指定核心触发阈值。
func newPassiveTestBattle(t *testing.T, iceThreshold, thunderThreshold int64, synergies ...engine.SkillTrigger) *engine.Battle {
	t.Helper()
	basic := engine.DamageSkillForTest("basic")
	hero := engine.UnitConfig{InstanceID: "hero", Team: pb.BattleTeam_BATTLE_TEAM_ATTACKER, MaxHP: 10000, Attack: 100, Speed: 100}
	boss := engine.UnitConfig{InstanceID: "boss", Team: pb.BattleTeam_BATTLE_TEAM_DEFENDER, MaxHP: 50000, Attack: 1000, Speed: 50, Skills: engine.NewSkillSet(basic, nil, nil)}
	var skills []engine.SkillConfig
	for i, threshold := range []int64{iceThreshold, thunderThreshold} {
		if threshold == 0 {
			continue
		}
		kind := []pb.EffectType{pb.EffectType_EFFECT_TYPE_ICE_BURST, pb.EffectType_EFFECT_TYPE_THUNDER}[i]
		id := 1001 + int32(i)
		rule := engine.SkillTrigger{ID: id, Charge: &engine.ChargeRule{Threshold: threshold, Gain: 1},
			Steps: []engine.SkillStep{{ID: id, TargetRule: pb.TargetRule_TARGET_RULE_ENEMY_ALL, Direct: &engine.EffectConfig{Kind: kind, CoefficientPermille: 1500}}}}
		skills = append(skills, engine.SkillConfig{Triggers: []engine.SkillTrigger{rule}})
	}
	for _, rule := range synergies {
		skills = append(skills, engine.SkillConfig{Triggers: []engine.SkillTrigger{rule}})
	}
	hero.Skills = engine.NewSkillSet(basic, nil, skills)
	b, err := engine.NewBattle(engine.Setup{BattleID: "passive", Rules: engine.Rules{ATBThreshold: 10000}, Units: []engine.UnitConfig{hero, boss}, Strategies: engine.DefaultStrategies()})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// passiveHit 提交普攻，并返回按事件顺序记录的各段伤害。
func passiveHit(t *testing.T, b *engine.Battle, now int64, seq uint64) []int64 {
	t.Helper()
	b.AdvanceClock(now)
	ack := b.ApplyInput(&pb.BattleInputReq{BattleId: b.ID(), UnitId: "hero", Sequence: seq, SkillId: "basic"}, pb.BattleTeam_BATTLE_TEAM_ATTACKER)
	if ack.GetCode() != pb_common.ErrCode_OK {
		t.Fatal(ack)
	}
	var result []int64
	for _, event := range b.Flush() {
		if event.GetType() == pb.BattleEventType_BATTLE_EVENT_TYPE_DAMAGE {
			result = append(result, event.GetAmount())
		}
	}
	return result
}

// TestPassiveIceSynergies 验证先结算冰爆再减速，碎冰仅在减速有效时增伤，玄冰甲回血加防。
func TestPassiveIceSynergies(t *testing.T) {
	slow := &engine.StatusConfig{ID: "10", Kind: pb.StatusType_STATUS_TYPE_ATTRIBUTE_MODIFIER, DurationMS: 2000, Modifier: engine.AttributeModifier{SpeedFlat: -12}}
	armor := &engine.StatusConfig{ID: "20", Kind: pb.StatusType_STATUS_TYPE_ATTRIBUTE_MODIFIER, DurationMS: 3000, Modifier: engine.AttributeModifier{DefenseFlat: 12}}
	b := newPassiveTestBattle(t, 1, 0,
		coreRule(1003, skill.EventAfterCore, skill.EffectCoreApplyStatus, coreConditions(t, []int32{1001}), engine.SkillStep{Status: slow, StatusTargetRule: pb.TargetRule_TARGET_RULE_ENEMY_ALL}, nil),
		coreRule(1004, skill.EventBeforeCoreDamage, skill.EffectCoreBonusDamage, coreConditions(t, []int32{1001}, trigger.Condition{Type: skill.ConditionSlowed}), engine.SkillStep{}, map[skill.ParamKey]int64{skill.ParamCoefficient: 800}),
		coreRule(1006, skill.EventAfterCore, skill.EffectCoreHealAndStatus, coreConditions(t, []int32{1001}), engine.SkillStep{TargetRule: pb.TargetRule_TARGET_RULE_SELF, Status: armor, StatusTargetRule: pb.TargetRule_TARGET_RULE_SELF}, map[skill.ParamKey]int64{skill.ParamCoefficient: 500}))
	if ack := b.ApplyInput(&pb.BattleInputReq{BattleId: b.ID(), UnitId: "boss", SkillId: "basic", Sequence: 1}, pb.BattleTeam_BATTLE_TEAM_DEFENDER); ack.GetCode() != pb_common.ErrCode_OK {
		t.Fatal(ack)
	}
	b.Flush()
	if got := passiveHit(t, b, 0, 1); !slices.Equal(got, []int64{100, 150}) {
		t.Fatal(got)
	}
	if b.UnitResults()[0].GetHp() != 9050 || b.Controls()[0].GetDefense() != 12 || b.Controls()[1].GetSpeed() != 38 {
		t.Fatal(b.Controls(), b.UnitResults())
	}
	if got := passiveHit(t, b, 100, 2); !slices.Equal(got, []int64{100, 230}) {
		t.Fatal(got)
	}
	if got := passiveHit(t, b, 2100, 3); !slices.Equal(got, []int64{100, 150}) {
		t.Fatalf("减速到期后碎冰仍增伤 %v", got)
	}
}

// TestPassiveDualCoreSynergy 验证先结算的核心可在同次攻击中充满另一核心，反向补充的积攒值留给下一击。
func TestPassiveDualCoreSynergy(t *testing.T) {
	b := newPassiveTestBattle(t, 2, 3,
		coreRule(1011, skill.EventAfterCore, skill.EffectCoreChargeOther, coreConditions(t, []int32{1001, 1002}), engine.SkillStep{}, map[skill.ParamKey]int64{skill.ParamGain: 1}),
		coreRule(1012, skill.EventAfterCore, skill.EffectCoreDamageAndStatus, coreConditions(t, []int32{1001, 1002}, trigger.Condition{Type: skill.ConditionComboWindow, Value: 3000}), engine.SkillStep{TargetRule: pb.TargetRule_TARGET_RULE_ENEMY_ALL,
			Status: &engine.StatusConfig{ID: "1", Kind: pb.StatusType_STATUS_TYPE_STUN, DurationMS: 2000}, StatusTargetRule: pb.TargetRule_TARGET_RULE_ENEMY_ALL}, map[skill.ParamKey]int64{skill.ParamCoefficient: 1800}))
	if got := passiveHit(t, b, 1000, 1); !slices.Equal(got, []int64{100}) {
		t.Fatal(got)
	}
	if got := passiveHit(t, b, 2000, 2); !slices.Equal(got, []int64{100, 150, 150, 180}) {
		t.Fatal(got)
	}
	if statuses := b.StatusSnapshot(); len(statuses) != 1 || statuses[0].GetStatusId() != "1" || statuses[0].GetUnitId() != "boss" {
		t.Fatal(statuses)
	}
	if got := passiveHit(t, b, 3000, 3); !slices.Equal(got, []int64{100, 150}) {
		t.Fatalf("反向充能或共鸣消耗异常 %v", got)
	}
}

// TestPassiveComboWindow 验证恰好三秒仍可共鸣，超过一毫秒则不能共鸣。
func TestPassiveComboWindow(t *testing.T) {
	for _, tc := range []struct {
		at   int64
		want []int64
	}{{3100, []int64{100, 150, 180}}, {3101, []int64{100, 150}}} {
		b := newPassiveTestBattle(t, 2, 3, coreRule(1012, skill.EventAfterCore, skill.EffectCoreDamageAndStatus, coreConditions(t, []int32{1001, 1002}, trigger.Condition{Type: skill.ConditionComboWindow, Value: 3000}), engine.SkillStep{TargetRule: pb.TargetRule_TARGET_RULE_ENEMY_ALL}, map[skill.ParamKey]int64{skill.ParamCoefficient: 1800}))
		passiveHit(t, b, 0, 1)
		passiveHit(t, b, 100, 2)
		if got := passiveHit(t, b, tc.at, 3); !slices.Equal(got, tc.want) {
			t.Fatalf("时间 %d，实际 %v，期望 %v", tc.at, got, tc.want)
		}
	}
}

// TestCustomChargeBuffWithoutHardcoding 验证任意新增的第三种积攒型自身 Buff（非冰爆/天雷）可直接挂载并参与联动。
func TestCustomChargeBuffWithoutHardcoding(t *testing.T) {
	swordQi := engine.SkillTrigger{
		ID:     1020,
		Charge: &engine.ChargeRule{Threshold: 2, Gain: 1},
		Steps:  []engine.SkillStep{{ID: 1020, TargetRule: pb.TargetRule_TARGET_RULE_ENEMY_ALL, Direct: &engine.EffectConfig{Kind: pb.EffectType_EFFECT_TYPE_DAMAGE, CoefficientPermille: 1200}}},
	}
	synergy := coreRule(1021, skill.EventAfterCore, skill.EffectCoreChargeOther, coreConditions(t, []int32{1020, 1002}), engine.SkillStep{}, map[skill.ParamKey]int64{skill.ParamGain: 1})
	// 同时携带 1001 冰爆(阈4)、1002 天雷(阈3)、1020 剑气(阈2)，且 1020 触发时给 1002 充 1 层。
	b := newPassiveTestBattle(t, 4, 3, swordQi, synergy)
	if got := passiveHit(t, b, 0, 1); !slices.Equal(got, []int64{100}) {
		t.Fatalf("第 1 击伤害 %v，预期 [100]", got)
	}
	// 第 2 击：1020 剑气满 2 层打出 120，并联动给 1002 天雷补 1 层使其提前满 3 层打出 150！
	if got := passiveHit(t, b, 100, 2); !slices.Equal(got, []int64{100, 120}) {
		t.Fatalf("第 2 击伤害 %v，预期 [100 120]", got)
	}
	// 第 3 击：1002 天雷因剑气充能触发 150 并反向给 1020 剑气充 1 层，紧接着本击命中使 1020 剑气再次满 2 层打出 120。
	if got := passiveHit(t, b, 200, 3); !slices.Equal(got, []int64{100, 150, 120}) {
		t.Fatalf("第 3 击双向联动伤害 %v，预期 [100 150 120]", got)
	}
}
