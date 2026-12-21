package engine

import (
	"github.com/gogu-x/gogs/battle/battle/internal/skill"
	"github.com/gogu-x/gogs/glconf"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
	"slices"
	"testing"
)

// commandTriggers 按传入顺序组装一次指令执行的所有效果。
func commandTriggers(event EventType, effects ...EffectConfig) []SkillTrigger {
	steps := make([]SkillStep, len(effects))
	for i := range effects {
		steps[i].Direct = &effects[i]
	}
	return []SkillTrigger{{Event: event, Steps: steps}}
}

// damageCommand 构造单体伤害技能，每次独立创建触发器和效果。
func damageCommand(id string) SkillConfig {
	event := skill.EventActiveCommand
	if id == "basic" {
		event = skill.EventBasicCommand
	}
	return SkillConfig{ID: id, TargetRule: pb.TargetRule_TARGET_RULE_ENEMY_SINGLE,
		Triggers: commandTriggers(event, EffectConfig{Kind: pb.EffectType_EFFECT_TYPE_DAMAGE, CoefficientPermille: 1000})}
}

// buildTriggeredSkills 在测试中复用正式角色技能编译入口。
func (c *Compiler) buildTriggeredSkills(role *pb.Role) ([]SkillConfig, error) {
	_, triggered, err := c.buildRoleSkills(role, nil)
	return triggered, err
}

// TestUnifiedSkillCatalog 对照正式技能及所属明细，确保普通技能与事件技能经过同一编译入口。
func TestUnifiedSkillCatalog(t *testing.T) {
	installSkillCatalog(t)
	c := NewCompiler()
	all := glconf.GetAllBattleSkillCfg()
	skills := make(map[int32]bool)
	for _, cfg := range all {
		skills[cfg.SkillID] = true
	}
	if len(skills) != 181 {
		t.Fatalf("应有181个技能，实际 %d", len(skills))
	}
	for _, cfg := range all {
		s, err := c.BuildSkill(cfg.CfgID)
		if err != nil {
			t.Fatalf("%d %v", cfg.CfgID, err)
		}
		if s.ConfigID != cfg.SkillID || len(s.Triggers) == 0 || (len(s.CommandSteps()) == 0) != (cfg.SkillType == glconf.SkillPassive) {
			t.Fatalf("技能 %d 触发与效果不符", cfg.CfgID)
		}
	}
}

// TestRoleSkillSnapshot 验证混合快照、默认技能以及非法技能的处理。
func TestRoleSkillSnapshot(t *testing.T) {
	installPassiveEffects(t)
	c := NewCompiler()
	config := &glconf.BattleRoleCfg{ActiveSkillIDs: []int32{3}}
	active, skills, err := c.buildRoleSkills(skillRole(1001, 2, 1002, 1003, 1011, 1012), config)
	if err != nil || len(active) != 1 || active[0].ID != "2" || len(skills) != 5 || skills[0].Triggers[0].Charge == nil || skills[0].Triggers[0].Steps[0].ID != 1001 || skills[2].Triggers[0].Steps[0].Status == nil {
		t.Fatalf("混合技能快照错误 %v", err)
	}
	rule := skills[4].Triggers[0]
	owner := EventUnit{ID: "hero", Team: pb.BattleTeam_BATTLE_TEAM_ATTACKER}
	ctx := EventContext{Kind: skill.EventKindPassive, Source: owner, PassiveID: 1002}
	for _, interval := range []int64{3000, 3001} {
		state := activeBehaviors.NewEventState()
		state.RecordPassive(1001, 0)
		state.RecordPassive(1002, interval)
		if state.Match(rule.ID, rule.Condition, ctx, owner, interval, nil) != (interval == 3000) {
			t.Fatalf("共鸣窗口未按配置判定，间隔 %d 毫秒", interval)
		}
	}
	active, _, err = c.buildRoleSkills(skillRole(1003), config)
	if err != nil || len(active) != 1 || active[0].ID != "3" {
		t.Fatalf("携带事件技能不应丢失默认技能 %v", err)
	}
	for _, role := range []*pb.Role{skillRole(1), skillRole(1001, 1001), skillRole(2, 2), skillRole(9999), {Skills: []*pb.RoleSkill{nil}}, skillRole(1001, 100102)} {
		if _, _, err := c.buildRoleSkills(role, config); err == nil {
			t.Fatalf("错误接受 %v", role)
		}
	}
	if _, err := c.commandSkill(1001, "active"); err == nil {
		t.Fatal("事件技能不得作为主动技能")
	}
}

// TestSkillCommandCatalog 用正式表逐一施放普攻和主动技能，逐一检查所有事件技能都不能通过指令释放。
func TestSkillCommandCatalog(t *testing.T) {
	installSkillCatalog(t)
	c := NewCompiler()
	basic, err := c.BuildSkill(1)
	if err != nil {
		t.Fatal(err)
	}
	counts := make(map[int32]int)
	for _, row := range glconf.GetAllBattleSkillCfg() {
		if row.CfgID != row.SkillID {
			continue
		}
		s, err := c.BuildSkill(row.CfgID)
		if err != nil {
			t.Fatal(err)
		}
		hero := UnitConfig{InstanceID: "hero", Team: pb.BattleTeam_BATTLE_TEAM_ATTACKER, MaxHP: 10000, Attack: 120, Defense: 20, Speed: 100, Skills: NewSkillSet(basic, nil, nil)}
		enemy := hero
		enemy.InstanceID, enemy.Team = "enemy", pb.BattleTeam_BATTLE_TEAM_DEFENDER
		switch row.SkillType {
		case glconf.SkillBasic:
			hero.Skills = NewSkillSet(s, nil, nil)
		case glconf.SkillActive:
			hero.Skills = hero.Skills.WithActive([]SkillConfig{s})
		case glconf.SkillPassive:
			hero.Skills = hero.Skills.WithTriggered([]SkillConfig{s})
		}
		b := startEventBattle(t, Setup{BattleID: "commands", Rules: Rules{ATBThreshold: 10000}, Strategies: DefaultStrategies(), Units: []UnitConfig{hero, enemy}})
		b.AdvanceClock(s.InitialCooldownMS)
		ack := b.ApplyInput(&pb.BattleInputReq{BattleId: b.ID(), UnitId: "hero", SkillId: s.ID, Sequence: 1}, hero.Team)
		allowed := row.SkillType != glconf.SkillPassive
		used := slices.ContainsFunc(b.Flush(), func(e *pb.BattleEvent) bool {
			return e.GetType() == pb.BattleEventType_BATTLE_EVENT_TYPE_SKILL_USED && e.GetSkillId() == s.ID
		})
		if (ack.GetCode() == pb_common.ErrCode_OK) != allowed || used != allowed {
			t.Fatalf("技能 %s 施放结果不符，回包 %v，出手 %t", s.ID, ack, used)
		}
		counts[row.SkillType]++
	}
	if counts[glconf.SkillBasic] != 15 || counts[glconf.SkillActive] != 86 || counts[glconf.SkillPassive] != 80 {
		t.Fatalf("技能类别数量变化 %v", counts)
	}
}

// tracingExecutor 记录同一执行器实际处理的效果编号。
type tracingExecutor struct {
	DefaultSkillExecutor
	effects []int32
}

// Execute 收集效果行后按正式逻辑执行。
func (e *tracingExecutor) Execute(ctx SkillExecutionContext) ([]EffectResolution, error) {
	for _, step := range ctx.Steps {
		e.effects = append(e.effects, step.EffectID)
	}
	return e.DefaultSkillExecutor.Execute(ctx)
}

// TestSharedSkillExecution 验证普攻、主动、积攒满值与后续联动都通过同一技能执行器。
func TestSharedSkillExecution(t *testing.T) {
	setup := jadeTestSetup(t, 1001, 1005)
	c := NewCompiler()
	basic, err := c.BuildSkill(1)
	if err != nil {
		t.Fatal(err)
	}
	spell, err := c.BuildSkill(2)
	if err != nil {
		t.Fatal(err)
	}
	hero := &setup.Units[0]
	hero.Skills = NewSkillSet(basic, []SkillConfig{spell}, hero.Skills.Triggered())
	exec := &tracingExecutor{}
	setup.Strategies.Skills = exec
	b := startEventBattle(t, setup)
	eventAction(t, b, 0, "hero", "1")
	eventAction(t, b, 10, "hero", "2")
	eventAction(t, b, 100, "hero", "1")
	if want := []int32{101, 201, 101, 100101, 100501}; !slices.Equal(exec.effects, want) {
		t.Fatalf("共用执行器的效果顺序 %v，期望 %v", exec.effects, want)
	}
}

// TestInvalidSkillRules 检查触发、条件、效果和引用损坏时能否在开战前发现。
func TestInvalidSkillRules(t *testing.T) {
	for _, tc := range []struct {
		name    string
		id      int32
		corrupt func()
	}{
		{"未指定触发时机", 1101, func() { glconf.GetBattleSkillTriggerCfg(11010).EventType = int32(skill.EventNone) }},
		{"未定义触发时机", 1101, func() { glconf.GetBattleSkillTriggerCfg(11010).EventType = 9999 }},
		{"指令挂到被动", 1005, func() { glconf.GetBattleSkillTriggerCfg(10050).EventType = int32(skill.EventActiveCommand) }},
		{"积攒增量为零", 1001, func() { glconf.GetBattleSkillConditionCfg(1001001).RefID = 0 }},
		{"充能类型不符", 1001, func() { glconf.GetBattleSkillEffectCfg(100101).ReportType = 5 }},
		{"无效关系", 1005, func() { glconf.GetBattleSkillTriggerCfg(10050).Relation = 4 }},
		{"非核心来源", 1005, func() { glconf.GetBattleSkillTriggerCfg(10050).SourceSkillIDs = []int32{2} }},
		{"错误条件类型", 1004, func() { glconf.GetBattleSkillConditionCfg(1004001).ConditionType = 9999 }},
		{"概率越界", 1009, func() {
			r := glconf.GetBattleSkillConditionCfg(1009001)
			r.ConditionType = int32(skill.ConditionChance)
			r.Value = 1001
		}},
		{"错误共鸣窗口", 1012, func() { glconf.GetBattleSkillConditionCfg(1012001).Value = -1 }},
		{"阶段上下文不兼容", 1101, func() { glconf.GetBattleSkillTriggerCfg(11010).EventType = int32(skill.EventMarkRecord) }},
		{"参数顺序错误", 1101, func() { glconf.GetBattleSkillEffectCfg(110101).ParamKeys = "duration_ms,defense" }},
		{"效果重复引用", 7, func() {
			rule := glconf.GetBattleSkillTriggerCfg(glconf.GetBattleSkillCfgNoErr(7).TriggerIDs[0])
			rule.EffectIDs = append(slices.Clone(rule.EffectIDs), rule.EffectIDs[0])
			reinstallSkillRules(t)
		}},
		{"普通伤害误用事件量", 1, func() { glconf.GetBattleSkillEffectCfg(101).ValueBasis = 1 }},
		{"技能状态未配置", 5, func() { glconf.GetBattleSkillEffectCfg(501).StatusID = 0 }},
		{"引用不存在的效果", 1103, func() {
			glconf.GetBattleSkillTriggerCfg(11031).EffectIDs = []int32{999999}
			reinstallSkillRules(t)
		}},
		{"引用不存在的触发", 1103, func() {
			glconf.GetBattleSkillCfgNoErr(1103).TriggerIDs = []int32{999999}
			reinstallSkillRules(t)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			installSkillCatalog(t)
			tc.corrupt()
			if _, err := NewCompiler().BuildSkill(tc.id); err == nil {
				t.Fatalf("技能 %d 的错误配置通过校验", tc.id)
			}
		})
	}
}

// TestInitialSpeedStatus 在入场时只记录状态事件，后续速度恢复时同步新的行动进度。
func TestInitialSpeedStatus(t *testing.T) {
	setup := jadeTestSetup(t)
	setup.Units[0].InitialStatus = []StatusConfig{{
		ID: "haste", Kind: pb.StatusType_STATUS_TYPE_ATTRIBUTE_MODIFIER, DurationMS: 300,
		Modifier: AttributeModifier{SpeedFlat: 100},
	}}
	b := startEventBattle(t, setup)
	start := b.Flush()
	if len(start) != 1 || start[0].GetStatusId() != "haste" || start[0].GetUpdatedControl() != nil || b.Controls()[0].GetSpeed() != 200 {
		t.Fatalf("初始加速状态或操作快照有误 %v", start)
	}
	end := b.AdvanceClock(300)
	if len(end) != 1 || end[0].GetUpdatedControl().GetSpeed() != 100 || b.Controls()[0].GetSpeed() != 100 {
		t.Fatalf("加速到期没有同步操作快照 %v", end)
	}
}

// TestCatalogStatusGroups 验证正式表中的三个状态条件可仅通过组号切换为同时满足。
func TestCatalogStatusGroups(t *testing.T) {
	installSkillCatalog(t)
	const id = 1004
	rows := glconf.GetSkillRules(id).Triggers[0]
	if len(rows.Conditions) != 3 {
		t.Fatalf("碎冰状态条件数 %d", len(rows.Conditions))
	}
	owner := EventUnit{ID: "hero", Team: pb.BattleTeam_BATTLE_TEAM_ATTACKER}
	ctx := EventContext{Kind: skill.EventKindPassive, Source: owner, PassiveID: 1001}
	statuses := []EventStatus{
		{Kind: pb.StatusType_STATUS_TYPE_STUN},
		{Kind: pb.StatusType_STATUS_TYPE_SILENCE},
		{Kind: pb.StatusType_STATUS_TYPE_ATTRIBUTE_MODIFIER, SpeedFlat: -10},
	}
	for _, together := range []bool{false, true} {
		if together {
			rows.Conditions = slices.Clone(rows.Conditions)
			for i, source := range rows.Conditions {
				row := *source
				row.GroupID = 1
				rows.Conditions[i] = &row
			}
		}
		rule, err := NewCompiler().compileTrigger(glconf.GetBattleSkillCfg(id), []glconf.SkillTriggerRows{rows}, rows)
		if err != nil {
			t.Fatal(err)
		}
		for mask := 0; mask < 8; mask++ {
			ctx.TargetStatuses = nil
			for i, status := range statuses {
				if mask&(1<<i) != 0 {
					ctx.TargetStatuses = append(ctx.TargetStatuses, status)
				}
			}
			state := activeBehaviors.NewEventState()
			want := mask == 7 || (!together && mask != 0)
			if state.Match(rule.ID, rule.Condition, ctx, owner, 0, nil) != want {
				t.Fatalf("同组 %v，目标状态 %v，应匹配 %v", together, ctx.TargetStatuses, want)
			}
		}
	}
}

// reinstallSkillRules 在测试修改引用列表后重建技能索引。
func reinstallSkillRules(t *testing.T) {
	t.Helper()
	if err := glconf.SetBattleSkillRulesForTest(glconf.GetAllBattleSkillTriggerCfg(), glconf.GetAllBattleSkillConditionCfg(), glconf.GetAllBattleSkillEffectCfg()); err != nil {
		t.Fatal(err)
	}
}

// TestGenericActionConfig 验证通用效果按名字校验参数，目标规则直接取自效果行。
func TestGenericActionConfig(t *testing.T) {
	for _, tc := range []struct {
		name string
		set  func(*glconf.BattleSkillEffectCfg)
	}{
		{"参数名错误", func(e *glconf.BattleSkillEffectCfg) { e.ParamKeys = "defense,duration_ms" }},
		{"缺少参数", func(e *glconf.BattleSkillEffectCfg) { e.ParamKeys, e.Params = "value", []int32{12} }},
		{"多余参数", func(e *glconf.BattleSkillEffectCfg) {
			e.ParamKeys, e.Params = "value,duration_ms,extra", []int32{12, 3000, 1}
		}},
		{"增减值为零", func(e *glconf.BattleSkillEffectCfg) { e.Params = []int32{0, 3000} }},
		{"持续时间为零", func(e *glconf.BattleSkillEffectCfg) { e.Params = []int32{12, 0} }},
		{"目标规则越界", func(e *glconf.BattleSkillEffectCfg) { e.TargetRule = 9 }},
		{"填写不读取的系数", func(e *glconf.BattleSkillEffectCfg) { e.Coefficient = 100 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			installSkillCatalog(t)
			tc.set(glconf.GetBattleSkillEffectCfg(210701))
			if _, err := NewCompiler().BuildSkill(2107); err == nil {
				t.Fatal("非法通用效果配置被接受")
			}
		})
	}
	installSkillCatalog(t)
	s, err := NewCompiler().BuildSkill(2107)
	if err != nil {
		t.Fatal(err)
	}
	step := s.Triggers[0].Steps[0]
	if step.Action == nil || step.TargetRule != pb.TargetRule_TARGET_RULE_ALLY_LOWEST_HP || step.Config.Param(skill.ParamValue) != 12 || step.Config.Param(skill.ParamDurationMS) != 3000 {
		t.Fatalf("雷衣应编译为防御增减、目标最低血友方 %+v", step)
	}
}
