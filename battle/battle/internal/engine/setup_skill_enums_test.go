package engine

import (
	"github.com/gogu-x/gogs/battle/battle/internal/skill"
	"github.com/gogu-x/gogs/glconf"
	"testing"
)

// TestSkillEnumBindings 检查同一触发时机可绑定不同的条件和效果，三个类型按各自编号解释。
func TestSkillEnumBindings(t *testing.T) {
	installSkillCatalog(t)
	for _, tc := range []struct {
		id         int32
		conditions []ConditionType
		effect     EffectType
	}{
		{1119, []ConditionType{skill.ConditionCount, skill.ConditionOtherCooldown}, skill.EffectShortenCooldown},
		{2110, []ConditionType{skill.ConditionAlways}, skill.EffectApplyHOT},
	} {
		rules := glconf.GetSkillRules(tc.id)
		if rules == nil || len(rules.Triggers) != 1 {
			t.Fatalf("技能 %d 应有一条出手后规则", tc.id)
		}
		rows := rules.Triggers[0]
		if rows.Rule.EventType != int32(skill.EventActiveCast) || rows.Rule.CooldownPolicy != int32(skill.CooldownMatch) {
			t.Fatalf("技能 %d 的时机或冷却策略不符", tc.id)
		}
		if len(rows.Conditions) != len(tc.conditions) || len(rows.Effects) != 1 || rows.Effects[0].EffectType != int32(tc.effect) {
			t.Fatalf("技能 %d 的条件或效果编号不符", tc.id)
		}
		for i, want := range tc.conditions {
			if rows.Conditions[i].ConditionType != int32(want) {
				t.Fatalf("技能 %d 条件 %d 应为 %d", tc.id, i, want)
			}
		}
	}
}

// TestInvalidSkillEnums 验证缺失、越界和不适用于当前阶段的枚举在编译时被拒绝。
func TestInvalidSkillEnums(t *testing.T) {
	for _, tc := range []struct {
		name string
		set  func()
	}{
		{"条件缺失", func() { glconf.GetBattleSkillConditionCfg(1101001).ConditionType = int32(skill.ConditionNone) }},
		{"条件参数不匹配", func() { glconf.GetBattleSkillConditionCfg(1101001).ConditionType = int32(skill.ConditionCastPair) }},
		{"已废弃的条件", func() { glconf.GetBattleSkillConditionCfg(1101001).ConditionType = 8 }},
		{"非法比较符", func() { glconf.GetBattleSkillConditionCfg(1101002).Compare = 7 }},
		{"非法取反", func() { glconf.GetBattleSkillConditionCfg(1101001).Negate = 2 }},
		{"非法用途", func() { glconf.GetBattleSkillConditionCfg(1101003).Scope = 2 }},
		{"同组重复", func() { glconf.GetBattleSkillConditionCfg(1101003).Scope = 0 }},
		{"计数筛选缺少计数方式", func() { glconf.GetBattleSkillTriggerCfg(11010).CounterType = 0 }},
		{"非法计数方式", func() { glconf.GetBattleSkillTriggerCfg(11010).CounterType = 5 }},
		{"效果缺失", func() { glconf.GetBattleSkillEffectCfg(110101).EffectType = int32(skill.EffectNone) }},
		{"效果未注册", func() { glconf.GetBattleSkillEffectCfg(110101).EffectType = -1 }},
		{"冷却缺失", func() { glconf.GetBattleSkillTriggerCfg(11010).CooldownPolicy = int32(skill.CooldownNone) }},
		{"冷却未注册", func() { glconf.GetBattleSkillTriggerCfg(11010).CooldownPolicy = 9999 }},
		{"同步阶段不能用出手冷却", func() { glconf.GetBattleSkillTriggerCfg(11010).CooldownPolicy = int32(skill.CooldownCast) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			installSkillCatalog(t)
			tc.set()
			if _, err := NewCompiler().BuildSkill(1101); err == nil {
				t.Fatal("非法配置被接受")
			}
		})
	}
}
