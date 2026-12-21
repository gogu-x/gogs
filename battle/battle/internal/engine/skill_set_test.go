package engine

import "testing"

// TestSkillSetViews 验证装备追加指令和重新装配后事件订阅、原始单位快照互不影响。
func TestSkillSetViews(t *testing.T) {
	basic, active := DamageSkillForTest("basic"), DamageSkillForTest("spell")
	passive := SkillConfig{ID: "reaction"}
	original := NewSkillSet(basic, []SkillConfig{active}, []SkillConfig{passive})
	equipped := original.WithActive(append(original.Active(), DamageSkillForTest("item")))
	equipped.Active()[0].CooldownMS = 8500
	if original.Active()[0].CooldownMS != 0 || len(original.Active()) != 1 || len(equipped.Active()) != 2 {
		t.Fatal("新装备修改了已有单位的指令或冷却配置")
	}
	for _, set := range []SkillSet{original, equipped} {
		if set.Basic().ID != "basic" || len(set.Triggered()) != 1 || set.Triggered()[0].ID != "reaction" {
			t.Fatal("追加指令覆盖了普攻或事件技能")
		}
	}
}

// TestSkillSetRejectsInvalidCommands 验证普攻、主动和事件技能的触发规则不能互换。
func TestSkillSetRejectsInvalidCommands(t *testing.T) {
	basic, active := DamageSkillForTest("basic"), DamageSkillForTest("spell")
	for _, set := range []SkillSet{
		{}, NewSkillSet(active, nil, nil),
		NewSkillSet(basic, []SkillConfig{basic}, nil),
		NewSkillSet(basic, []SkillConfig{{ID: "missing"}}, nil),
		NewSkillSet(basic, nil, []SkillConfig{active}),
	} {
		setup := testSetup()
		setup.Units[0].Skills = set
		if _, err := NewBattle(setup); err == nil {
			t.Fatalf("错误接受非法指令配置 %+v", set)
		}
	}
}
