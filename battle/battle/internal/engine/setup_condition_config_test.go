package engine

import (
	"github.com/gogu-x/gogs/battle/battle/internal/skill"
	"github.com/gogu-x/gogs/glconf"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
	"slices"
	"testing"
)

// TestCatalogConditions 核实正式表所有指令与事件均显式配置条件，防止迁移时悄悄丢失限制。
func TestCatalogConditions(t *testing.T) {
	installSkillCatalog(t)
	seen := map[[3]int32]bool{}
	for _, cfg := range glconf.GetAllBattleSkillCfg() {
		rules := glconf.GetSkillRules(cfg.CfgID)
		if rules == nil || len(rules.Triggers) == 0 {
			t.Fatalf("技能 %d 没有触发规则", cfg.CfgID)
		}
		for _, rule := range rules.Triggers {
			hasTrigger := false
			for _, row := range rule.Conditions {
				if row == nil || seen[[3]int32{cfg.CfgID, rule.Rule.CfgID, row.CfgID}] {
					t.Fatalf("规则 %d 的条件引用异常", rule.Rule.CfgID)
				}
				seen[[3]int32{cfg.CfgID, rule.Rule.CfgID, row.CfgID}] = true
				if ConditionScope(row.Scope) == skill.ScopeTrigger {
					hasTrigger = true
				}
			}
			if !hasTrigger {
				t.Fatalf("规则 %d 未配置触发条件", rule.Rule.CfgID)
			}
		}
	}
	used := make(map[int32]bool)
	for key := range seen {
		used[key[2]] = true
	}
	if len(used) != len(glconf.GetAllBattleSkillConditionCfg()) {
		t.Fatal("存在未使用的条件")
	}
}

// TestConfiguredCombo 只改破阵条件行，验证阈值、分组、计数筛选与已编译快照相互独立。
func TestConfiguredCombo(t *testing.T) {
	for _, tc := range []struct {
		name          string
		group, negate int32
		want          int64
	}{
		{"两个条件任选其一", 2, 1, 12},
		{"反击且次数达标", 1, 1, 20},
		{"只统计反击", 2, 0, 20},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setup := jadeTestSetup(t, 1101)
			original := startEventBattle(t, setup)
			count := glconf.GetBattleSkillConditionCfg(1101002)
			count.Value, count.GroupID = 2, tc.group
			glconf.GetBattleSkillConditionCfg(1101003).Negate = tc.negate
			jadeEquip(t, &setup.Units[0], 1101)
			modified := startEventBattle(t, setup)
			for _, battle := range []*Battle{original, modified} {
				eventAction(t, battle, 0, "hero", "basic")
				if got := battle.Controls()[1].GetDefense(); got != 20 {
					t.Fatalf("首次攻击不应计数两次，防御 %d", got)
				}
				eventAction(t, battle, 100, "hero", "basic")
			}
			if got := modified.Controls()[1].GetDefense(); got != tc.want {
				t.Fatalf("改表后防御 %d，预期 %d", got, tc.want)
			}
			if got := original.Controls()[1].GetDefense(); got != 20 {
				t.Fatal("重编译影响了原有战斗")
			}
		})
	}
}

// TestConfiguredCommand 用目标血量替换主动技能的默认条件，验证拒绝出手时不消耗冷却。
func TestConfiguredCommand(t *testing.T) {
	setup := jadeTestSetup(t)
	cond := glconf.GetBattleSkillConditionCfg(2001)
	cond.ConditionType, cond.RefID, cond.Value, cond.Compare = int32(skill.ConditionHPRatio), 0, 980, int32(skill.CompareAtMost)
	spell, err := NewCompiler().BuildSkill(2)
	if err != nil {
		t.Fatal(err)
	}
	hero := &setup.Units[0]
	hero.Skills = hero.Skills.WithActive([]SkillConfig{spell})
	b := startEventBattle(t, setup)
	if _, ok := b.AvailableSkills("hero")["2"]; ok {
		t.Fatal("满血目标不应通过机器人预览")
	}
	ack := b.ApplyInput(&pb.BattleInputReq{BattleId: b.ID(), UnitId: "hero", SkillId: "2", Sequence: 1}, hero.Team)
	if ack.GetCode() == pb_common.ErrCode_OK {
		t.Fatal("满血时应拒绝施放")
	}
	eventAction(t, b, 1, "hero", "basic")
	if _, ok := b.AvailableSkills("hero")["2"]; !ok {
		t.Fatal("目标恰好剩余 980‰ 时应允许施放")
	}
	eventAction(t, b, 2, "hero", "2")
}

// TestConfiguredCharge 验证积攒满值时仍须满足同组条件，未触发时保留进度。
func TestConfiguredCharge(t *testing.T) {
	setup := jadeTestSetup(t)
	all := glconf.GetAllBattleSkillConditionCfg()
	extra := &glconf.BattleSkillConditionCfg{CfgID: 1001002, GroupID: 1, ConditionType: int32(skill.ConditionHPRatio), Value: 920, Compare: int32(skill.CompareAtMost)}
	charge := glconf.GetBattleSkillTriggerCfg(10010)
	charge.ConditionIDs = append(slices.Clone(charge.ConditionIDs), extra.CfgID)
	if err := glconf.SetBattleSkillRulesForTest(glconf.GetAllBattleSkillTriggerCfg(), append(all, extra), glconf.GetAllBattleSkillEffectCfg()); err != nil {
		t.Fatal(err)
	}
	jadeEquip(t, &setup.Units[0], 1001)
	b := startEventBattle(t, setup)
	for i := int64(0); i < 4; i++ {
		events := eventAction(t, b, i*100, "hero", "basic")
		if got := jadeEventAmount(events, 1001); (got > 0) != (i == 3) {
			t.Fatalf("第 %d 击冰爆伤害 %d", i+1, got)
		}
	}
}
