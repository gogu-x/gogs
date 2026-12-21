package engine

import (
	"github.com/gogu-x/gogs/battle/battle/internal/skill"
	"github.com/gogu-x/gogs/glconf"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
	"testing"
)

// TestEventConditionGroups 验证不同状态可分别取反、组内组合，且同组内不会跨状态错误取反。
func TestEventConditionGroups(t *testing.T) {
	rows := glconf.SkillTriggerRows{
		Rule: &glconf.BattleSkillTriggerCfg{Relation: int32(skill.RelationSelf), SourceSkillIDs: []int32{9001}},
		Conditions: []*glconf.BattleSkillConditionCfg{
			{GroupID: 1, ConditionType: int32(skill.ConditionHasStatus), RefID: int32(pb.StatusType_STATUS_TYPE_STUN)},
			{GroupID: 1, ConditionType: int32(skill.ConditionHasStatus), RefID: int32(pb.StatusType_STATUS_TYPE_SILENCE), Negate: 1},
			{GroupID: 2, ConditionType: int32(skill.ConditionSlowed)},
		},
	}
	rule, err := compileEventConditions(&glconf.BattleSkillCfg{}, rows, skill.EventBeforeCoreDamage, skill.CooldownMatch)
	if err != nil {
		t.Fatal(err)
	}
	owner := EventUnit{ID: "hero", Team: pb.BattleTeam_BATTLE_TEAM_ATTACKER}
	stun := EventStatus{Kind: pb.StatusType_STATUS_TYPE_STUN}
	silence := EventStatus{Kind: pb.StatusType_STATUS_TYPE_SILENCE}
	slow := EventStatus{Kind: pb.StatusType_STATUS_TYPE_ATTRIBUTE_MODIFIER, SpeedFlat: -1}
	for _, tc := range []struct {
		statuses []EventStatus
		want     bool
	}{
		{nil, false},
		{[]EventStatus{stun}, true},
		{[]EventStatus{silence}, false},
		{[]EventStatus{stun, silence}, false},
		{[]EventStatus{stun, silence, slow}, true},
		{[]EventStatus{slow}, true},
		{[]EventStatus{{Kind: pb.StatusType_STATUS_TYPE_ATTRIBUTE_MODIFIER, SpeedFlat: 1}}, false},
	} {
		state := activeBehaviors.NewEventState()
		ctx := EventContext{Kind: skill.EventKindPassive, PassiveID: 9001, Source: owner, TargetStatuses: tc.statuses}
		if got := state.Match(1, rule, ctx, owner, 0, nil); got != tc.want {
			t.Fatalf("状态 %v 匹配 %v，期望 %v", tc.statuses, got, tc.want)
		}
	}
}

// TestInvalidEventConditions 阻止无效比较、错误时机、重复和恒真条件与其他条件混用。
func TestInvalidEventConditions(t *testing.T) {
	every := &glconf.BattleSkillConditionCfg{GroupID: 1, ConditionType: int32(skill.ConditionEvery), Value: 2}
	always := &glconf.BattleSkillConditionCfg{GroupID: 1, ConditionType: int32(skill.ConditionAlways)}
	for _, conditions := range [][]*glconf.BattleSkillConditionCfg{
		{always, every},
		{every, every},
		{{GroupID: 1, ConditionType: int32(skill.ConditionEvery), Value: 2, Scope: int32(skill.ScopeCounter)}},
		{{GroupID: 1, ConditionType: int32(skill.ConditionEvery), Value: 2, Compare: int32(skill.CompareEqual)}},
		{{GroupID: 1, ConditionType: int32(skill.ConditionEvery), Value: 2, Negate: 2}},
		{{GroupID: 1, ConditionType: int32(skill.ConditionAlways), Negate: 1}},
		{{GroupID: 1, ConditionType: int32(skill.ConditionSlowed)}},
		{{GroupID: 1, ConditionType: int32(skill.ConditionHasStatus), RefID: int32(pb.StatusType_STATUS_TYPE_STUN)}},
		{{GroupID: 1, ConditionType: int32(skill.ConditionChance), Value: 1001}},
		{{GroupID: 1, ConditionType: int32(skill.ConditionComboWindow), Value: 500}},
	} {
		rows := glconf.SkillTriggerRows{Rule: &glconf.BattleSkillTriggerCfg{Relation: int32(skill.RelationSelf)}, Conditions: conditions}
		if _, err := compileEventConditions(&glconf.BattleSkillCfg{}, rows, skill.EventAfterCore, skill.CooldownMatch); err == nil {
			t.Fatalf("事件错误接受条件 %+v", conditions[0])
		}
	}
}
