package glconf

import (
	"testing"

	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
)

// TestBattlePassiveEventConfig 验证七类事件的治疗基数、来源过滤和效果组合。
func TestBattlePassiveEventConfig(t *testing.T) {
	cfg := BattlePassiveCfg{
		CfgID: 1, TriggerMode: PassiveTriggerEvent, TriggerRelation: PassiveRelationSelf,
		TargetRule: int32(pb.TargetRule_TARGET_RULE_SELF), HealCoefficientPermille: 200,
	}
	for event := PassiveEventAttack; event <= PassiveEventPassive; event++ {
		cfg.TriggerEvent = event
		for basis := PassiveHealAttack; basis <= PassiveHealMaxHP; basis++ {
			cfg.HealBasis = basis
			want := basis != PassiveHealEventAmount || event == PassiveEventDamaged || event == PassiveEventCritical ||
				event == PassiveEventHeal || event == PassiveEventDeath
			if ValidBattlePassiveCfg(&cfg) != want {
				t.Fatalf("事件 %d 和治疗基数 %d 校验结果应为 %t", event, basis, want)
			}
		}
	}
	cfg = BattlePassiveCfg{
		CfgID: 2, TriggerMode: PassiveTriggerEvent, TriggerEvent: PassiveEventPassive,
		SourcePassiveIDs: []int32{1001, 1002}, TriggerRelation: PassiveRelationAlly,
		TriggerEveryN: 2, TriggerCooldownMS: 500, TriggerChancePermille: 1000,
		StatusID: 1, StatusTargetRule: int32(pb.TargetRule_TARGET_RULE_ENEMY_ALL),
	}
	if !ValidBattlePassiveCfg(&cfg) {
		t.Fatal("应允许仅附加状态并指定多个核心来源")
	}
	cfg.DamageCoefficientPermille = 1500
	cfg.TargetRule = int32(pb.TargetRule_TARGET_RULE_ENEMY_SINGLE)
	cfg.EffectType = int32(pb.EffectType_EFFECT_TYPE_DAMAGE)
	if !ValidBattlePassiveCfg(&cfg) {
		t.Fatal("应允许单体伤害同时附加群体状态")
	}
	cfg.SourcePassiveIDs = nil
	cfg.TriggerRelation = PassiveRelationEnemy
	cfg.TriggerChancePermille, cfg.TriggerEveryN = 1, 1
	cfg.DamageCoefficientPermille, cfg.HealCoefficientPermille = 0, 500
	cfg.TargetRule = int32(pb.TargetRule_TARGET_RULE_ALLY_LOWEST_HP)
	cfg.EffectType = int32(pb.EffectType_EFFECT_TYPE_HEAL)
	if !ValidBattlePassiveCfg(&cfg) {
		t.Fatal("应允许监听任意敌方核心并治疗友方、附加状态")
	}
}

// TestBattlePassiveEventInvalid 验证配置加载时拒绝无效触发条件、缺失目标和互斥字段。
func TestBattlePassiveEventInvalid(t *testing.T) {
	base := BattlePassiveCfg{
		CfgID: 1, TriggerMode: PassiveTriggerEvent, TriggerEvent: PassiveEventDamaged,
		TriggerRelation: PassiveRelationSelf, DamageCoefficientPermille: 500,
		TargetRule: int32(pb.TargetRule_TARGET_RULE_ENEMY_SINGLE),
	}
	if !ValidBattlePassiveCfg(&base) {
		t.Fatal("基础事件配置应有效")
	}
	for name, change := range map[string]func(*BattlePassiveCfg){
		"无事件":       func(c *BattlePassiveCfg) { c.TriggerEvent = 0 },
		"未知事件":      func(c *BattlePassiveCfg) { c.TriggerEvent = 8 },
		"无关系":       func(c *BattlePassiveCfg) { c.TriggerRelation = 0 },
		"未知关系":      func(c *BattlePassiveCfg) { c.TriggerRelation = 4 },
		"负概率":       func(c *BattlePassiveCfg) { c.TriggerChancePermille = -1 },
		"概率过大":      func(c *BattlePassiveCfg) { c.TriggerChancePermille = 1001 },
		"负冷却":       func(c *BattlePassiveCfg) { c.TriggerCooldownMS = -1 },
		"负次数":       func(c *BattlePassiveCfg) { c.TriggerEveryN = -1 },
		"受伤指定来源":    func(c *BattlePassiveCfg) { c.SourcePassiveIDs = []int32{1001} },
		"无效来源":      func(c *BattlePassiveCfg) { c.TriggerEvent, c.SourcePassiveIDs = PassiveEventPassive, []int32{1001, 0} },
		"无效果":       func(c *BattlePassiveCfg) { c.DamageCoefficientPermille, c.TargetRule = 0, 0 },
		"负伤害":       func(c *BattlePassiveCfg) { c.DamageCoefficientPermille = -1 },
		"负治疗":       func(c *BattlePassiveCfg) { c.HealCoefficientPermille = -1 },
		"伤害和治疗同时配置": func(c *BattlePassiveCfg) { c.HealCoefficientPermille = 1 },
		"伤害指定治疗基数":  func(c *BattlePassiveCfg) { c.HealBasis = PassiveHealMaxHP },
		"未知治疗基数": func(c *BattlePassiveCfg) {
			c.DamageCoefficientPermille, c.HealCoefficientPermille, c.HealBasis = 0, 500, 3
		},
		"类型不匹配":  func(c *BattlePassiveCfg) { c.EffectType = int32(pb.EffectType_EFFECT_TYPE_ICE_BURST) },
		"缺少伤害目标": func(c *BattlePassiveCfg) { c.TargetRule = 0 },
		"未知目标":   func(c *BattlePassiveCfg) { c.TargetRule = 9 },
		"缺少状态目标": func(c *BattlePassiveCfg) { c.StatusID = 1 },
		"多余状态目标": func(c *BattlePassiveCfg) { c.StatusTargetRule = 1 },
		"积攒阈值":   func(c *BattlePassiveCfg) { c.TriggerThreshold = 1 },
		"积攒增量":   func(c *BattlePassiveCfg) { c.GainPerHit = 1 },
		"强化伤害":   func(c *BattlePassiveCfg) { c.BonusDamagePermille = 1 },
		"核心互充":   func(c *BattlePassiveCfg) { c.BonusChargeGain = 1 },
		"共鸣窗口":   func(c *BattlePassiveCfg) { c.ComboWindowMS = 1 },
		"目标减益":   func(c *BattlePassiveCfg) { c.RequireTargetDebuff = 1 },
	} {
		cfg := base
		change(&cfg)
		if ValidBattlePassiveCfg(&cfg) {
			t.Errorf("%s 应被拒绝", name)
		}
	}
}
