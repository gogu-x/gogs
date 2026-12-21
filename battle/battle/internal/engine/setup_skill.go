package engine

import (
	"fmt"
	"github.com/gogu-x/gogs/battle/battle/internal/skill"
	"github.com/gogu-x/gogs/glconf"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
	"slices"
	"strconv"
	"strings"
)

// compileSkill 将一个技能档位的触发、条件和效果编译为独立的战斗快照。运行中不再查表。
// id 为档位编号，联动、冷却和战报统一使用档位所属的技能编号。
func (c *Compiler) compileSkill(id int32) (SkillConfig, error) {
	var empty SkillConfig
	cfg, rows := glconf.GetBattleSkillCfgNoErr(id), glconf.GetSkillRules(id)
	if cfg == nil || rows == nil {
		return empty, fmt.Errorf("技能档位 %d 不存在", id)
	}
	if rows.Invalid != "" {
		return empty, fmt.Errorf("技能档位 %d: %s", id, rows.Invalid)
	}
	if id <= 0 || cfg.SkillID <= 0 || len(rows.Triggers) == 0 || cfg.CooldownMS < 0 || cfg.InitialCooldownMS < 0 || cfg.MonsterWindupMS < 0 {
		return empty, fmt.Errorf("技能 %d 缺少触发规则或时间配置无效", id)
	}
	command := skill.EventNone
	switch {
	case cfg.SkillType == glconf.SkillBasic && cfg.CastRule == "basic":
		command = skill.EventBasicCommand
	case cfg.SkillType == glconf.SkillActive && cfg.CastRule == "active":
		command = skill.EventActiveCommand
	case cfg.SkillType == glconf.SkillPassive && cfg.CastRule == "passive":
		if cfg.InitialCooldownMS != 0 || cfg.MonsterWindupMS != 0 {
			return empty, fmt.Errorf("事件技能 %d 不支持举刀或入场冷却", id)
		}
	default:
		return empty, fmt.Errorf("技能 %d 类型与释放规则不符", id)
	}
	result := SkillConfig{ConfigID: cfg.SkillID, ID: strconv.Itoa(int(cfg.SkillID)), CastRule: cfg.CastRule, MonsterWindupMS: int64(cfg.MonsterWindupMS),
		InitialCooldownMS: int64(cfg.InitialCooldownMS), CooldownMS: int64(cfg.CooldownMS), TargetRule: pb.TargetRule(cfg.TargetRule)}
	var commands, cores int
	for _, row := range rows.Triggers {
		rule, err := c.compileTrigger(cfg, rows.Triggers, row)
		if err != nil {
			return empty, fmt.Errorf("技能 %d 触发 %d: %w", id, row.Rule.CfgID, err)
		}
		switch rule.Event {
		case skill.EventBasicCommand, skill.EventActiveCommand:
			if rule.Event != command {
				return empty, fmt.Errorf("技能 %d 不能响应触发时机 %d", id, rule.Event)
			}
			commands++
		case skill.EventAttackFinished:
			cores++
		}
		result.Triggers = append(result.Triggers, rule)
	}
	if (command != skill.EventNone && (commands != 1 || len(rows.Triggers) != 1)) || cores > 1 {
		return empty, fmt.Errorf("技能 %d 的出手或积攒规则数量错误", id)
	}
	return result, nil
}

// compileTrigger 先校验事件及其条件，再绑定按顺序排列的效果处理器。all 为同一档位的全部触发规则。
func (c *Compiler) compileTrigger(cfg *glconf.BattleSkillCfg, all []glconf.SkillTriggerRows, rows glconf.SkillTriggerRows) (SkillTrigger, error) {
	r := rows.Rule
	timing := EventType(r.EventType)
	if !timing.Valid() {
		return SkillTrigger{}, fmt.Errorf("无效的技能触发时机 %d", r.EventType)
	}
	out := SkillTrigger{ID: r.CfgID, Event: timing, Priority: r.Priority, Sources: slices.Clone(r.SourceSkillIDs)}
	if r.CfgID <= 0 || len(rows.Effects) == 0 {
		return out, fmt.Errorf("缺少触发或效果")
	}
	kind := EventKindOf(timing)
	if (kind != 0 || timing == skill.EventAttackFinished) && r.CounterType != 0 {
		return out, fmt.Errorf("事件和积攒不支持同步计数")
	}
	policy := CooldownPolicy(r.CooldownPolicy)
	for i, id := range out.Sources {
		source := glconf.GetBattleSkillBySkillID(id)
		if source == nil || id == cfg.SkillID && !sharesEffects(all, rows) || slices.Contains(out.Sources[:i], id) {
			return out, fmt.Errorf("来源技能 %d 不存在、重复或自引用", id)
		}
		if kind == skill.EventKindPassive && !isChargeSkill(source) {
			return out, fmt.Errorf("来源技能 %d 不是积攒型效果 Buff", id)
		}
	}
	switch timing {
	case skill.EventBasicCommand, skill.EventActiveCommand:
		if policy != skill.CooldownCast || r.Relation != int32(skill.RelationSelf) || len(out.Sources) != 0 {
			return out, fmt.Errorf("出手条件无效")
		}
		phase, err := CompilePhaseCondition(timing, policy, CounterType(r.CounterType), rows.Conditions)
		if err != nil {
			return out, err
		}
		out.Phase = phase
	case skill.EventAttackFinished:
		if r.Relation != int32(skill.RelationSelf) || policy != skill.CooldownMatch || len(out.Sources) != 0 || len(rows.Effects) != 1 || cfg.CooldownMS != 0 {
			return out, fmt.Errorf("积攒规则无效")
		}
		progress, phase, err := CompileChargeCondition(rows.Conditions)
		if err != nil {
			return out, err
		}
		if buffRow := glconf.GetBattleBuffCfgNoErr(cfg.SkillID); buffRow != nil {
			buffCfg, _, err := CompileBuff(buffRow)
			if err != nil {
				return out, err
			}
			out.Buff = buffCfg
		}
		out.Charge, out.Phase = progress, phase
	default:
		if kind != 0 {
			rule, err := compileEventConditions(cfg, rows, timing, policy)
			if err != nil {
				return out, err
			}
			out.Condition = rule
		} else {
			phase, err := CompilePhaseCondition(timing, policy, CounterType(r.CounterType), rows.Conditions)
			if err != nil {
				return out, err
			}
			out.Phase = phase
			out.Phase.CooldownMS = int64(cfg.CooldownMS)
			if r.Relation != 0 {
				return out, fmt.Errorf("同步阶段不能指定阵营")
			}
		}
	}
	for i, e := range rows.Effects {
		if e.CfgID <= 0 || slices.Contains(rows.Effects[:i], e) || e.Coefficient < 0 || e.Flat < 0 || e.ExtraChancePermille < 0 || e.ExtraChancePermille > 1000 || e.DurationMS < 0 || e.SharedStatus < 0 || e.SharedStatus > 1 {
			return out, fmt.Errorf("效果 %d 参数或顺序无效", e.CfgID)
		}
		step, err := c.compileEffect(cfg, rows, timing, e)
		if err != nil {
			return out, fmt.Errorf("效果 %d 类型 %d: %w", e.CfgID, e.EffectType, err)
		}
		out.Steps = append(out.Steps, step)
	}
	return out, nil
}

// compileEffect 复用相同的普通效果定义，额外机制按效果类型注册，技能编号只用于来源与战报。
func (c *Compiler) compileEffect(cfg *glconf.BattleSkillCfg, rows glconf.SkillTriggerRows, timing EventType, e *glconf.BattleSkillEffectCfg) (SkillStep, error) {
	effect := EffectType(e.EffectType)
	step := SkillStep{ID: cfg.SkillID, EffectID: e.CfgID, ReportType: pb.EffectType(e.ReportType),
		TargetRule: pb.TargetRule(e.TargetRule), StatusTargetRule: pb.TargetRule(e.StatusTargetRule)}
	if step.TargetRule == 0 {
		step.TargetRule = pb.TargetRule(cfg.TargetRule)
	}
	if step.StatusTargetRule == 0 {
		step.StatusTargetRule = step.TargetRule
	}
	if e.StatusID > 0 {
		status, err := c.buildStatus(e.StatusID)
		if err != nil {
			return step, err
		}
		if e.DurationMS > 0 {
			status.DurationMS = int64(e.DurationMS)
		}
		status.Shared = e.SharedStatus == 1
		if err := status.Validate(); err != nil {
			return step, err
		}
		step.Status = &status
	} else if e.StatusID < 0 || e.DurationMS != 0 || e.SharedStatus != 0 || e.StatusTargetRule != 0 {
		return step, fmt.Errorf("缺少状态")
	}
	command := timing == skill.EventBasicCommand || timing == skill.EventActiveCommand
	charge := timing == skill.EventAttackFinished
	if !command && !charge && EventKindOf(timing) == 0 {
		return compilePhase(timing, effect, e, step)
	}
	if def, ok := c.effectDefinitions[effect]; ok {
		if len(e.Params) > 0 || e.ParamKeys != "" || step.TargetRule < 1 || step.TargetRule > 4 || step.StatusTargetRule < 1 || step.StatusTargetRule > 4 {
			return step, fmt.Errorf("普通效果参数或选取规则无效")
		}
		if timing == skill.EventBeforeCoreDamage || def.RequiresStatus != (step.Status != nil) || command && step.TargetRule != pb.TargetRule(cfg.TargetRule) {
			return step, fmt.Errorf("效果与触发时点或状态不符")
		}
		if charge {
			if buffRow := glconf.GetBattleBuffCfgNoErr(cfg.SkillID); buffRow != nil && buffRow.ReportType != 0 && buffRow.ReportType != e.ReportType {
				return step, fmt.Errorf("积攒效果战报类型与 BattleBuffCfg 不符")
			} else if cfg.ChargeKind != 0 && cfg.ChargeKind != e.ReportType {
				return step, fmt.Errorf("积攒效果与主表不符")
			}
		}
		if err := validateDirectEffect(e, def.Kind, charge); err != nil {
			return step, err
		}
		kind := EventKindOf(timing)
		if e.ValueBasis < 0 || e.ValueBasis > 2 || e.ValueBasis != 0 && (command || charge || def.Kind != pb.EffectType_EFFECT_TYPE_HEAL || e.Flat != 0) ||
			e.ValueBasis == 1 && kind != skill.EventKindDamaged && kind != skill.EventKindCritical && kind != skill.EventKindHeal && kind != skill.EventKindDeath {
			return step, fmt.Errorf("治疗基数与事件不符")
		}
		directKind := def.Kind
		if charge && e.ReportType != 0 {
			directKind = pb.EffectType(e.ReportType)
		}
		step.Direct = &EffectConfig{Kind: directKind, CoefficientPermille: int64(e.Coefficient), Flat: e.Flat, Status: step.Status}
		if step.Status != nil {
			step.Direct.StatusID = step.Status.ID
		}
		if !command && !charge {
			step.Handler = EventEffect(e.ValueBasis == 1, e.ValueBasis == 2)
		}
		return step, nil
	}
	if command {
		return step, fmt.Errorf("出手技能仅支持直出效果")
	}
	action := LookupAction(effect)
	if action == nil {
		return step, fmt.Errorf("处理器未注册或触发时点无效")
	}
	return compileAction(timing, action, e, len(rows.Rule.SourceSkillIDs), step)
}

// sharesEffects 判断同一档位是否有另一条规则引用完全相同的效果列表。多时点技能借此监听自身发出的时点。
func sharesEffects(all []glconf.SkillTriggerRows, rows glconf.SkillTriggerRows) bool {
	for _, other := range all {
		if other.Rule != rows.Rule && slices.Equal(other.Rule.EffectIDs, rows.Rule.EffectIDs) {
			return true
		}
	}
	return false
}

// compilePhase 统一将同步阶段效果编译为 skill.Action：由效果自身按参数名、触发时机与目标规则校验。
func compilePhase(timing EventType, effect EffectType, e *glconf.BattleSkillEffectCfg, step SkillStep) (SkillStep, error) {
	action := LookupAction(effect)
	if action == nil {
		return step, fmt.Errorf("阶段效果未注册")
	}
	return compileAction(timing, action, e, 0, step)
}

// compileAction 统一绑定非直出效果（5~51：核心联动与同步阶段动作），参数全部按名校验。
func compileAction(timing EventType, action Action, e *glconf.BattleSkillEffectCfg, sources int, step SkillStep) (SkillStep, error) {
	if e.Coefficient != 0 || e.Flat != 0 || e.ValueBasis != 0 || e.ExtraChancePermille != 0 {
		return step, fmt.Errorf("动作效果填写了不读取的字段")
	}
	core, isCore := action.(skill.CoreAction)
	if isCore {
		if EventKindOf(timing) == 0 || step.TargetRule < 1 || step.TargetRule > 4 || step.StatusTargetRule < 1 || step.StatusTargetRule > 4 {
			return step, fmt.Errorf("核心联动动作的时机或目标规则无效")
		}
		if (step.Status != nil) != core.NeedsStatus() || sources < core.MinSources() {
			return step, fmt.Errorf("核心联动动作缺少必需的状态或来源技能")
		}
	} else {
		if EventKindOf(timing) != 0 {
			return step, fmt.Errorf("同步阶段动作不能挂接在通用事件时机")
		}
		if e.TargetRule < 0 || e.TargetRule > int32(pb.TargetRule_TARGET_RULE_SELF) || e.StatusID != 0 {
			return step, fmt.Errorf("通用效果的目标规则无效或填写了不读取的状态字段")
		}
	}
	var keys []string
	if e.ParamKeys != "" {
		keys = strings.Split(e.ParamKeys, ",")
	}
	values := make([]int64, len(e.Params))
	for i, v := range e.Params {
		values[i] = int64(v)
	}
	cfg, err := NewActionConfig(keys, values)
	if err != nil {
		return step, err
	}
	targetRule := pb.TargetRule(e.TargetRule)
	if isCore {
		targetRule = step.TargetRule
	} else if ca, ok := action.(skill.ContextAction); ok && ca.SelfTargeted() && targetRule != pb.TargetRule_TARGET_RULE_UNSPECIFIED {
		return step, fmt.Errorf("自选目标或上下文效果的 target_rule 必须为 0")
	}
	if err := action.Check(timing, targetRule, cfg); err != nil {
		return step, err
	}
	step.TargetRule, step.Action, step.Config = targetRule, action, cfg
	return step, nil
}

// isChargeSkill 判断技能是否配置为积攒型效果 Buff（来自 BattleBuffCfg 或包含 EventAttackFinished 积攒规则）。
func isChargeSkill(source *glconf.BattleSkillCfg) bool {
	if source == nil {
		return false
	}
	if glconf.GetBattleBuffCfgNoErr(source.SkillID) != nil || source.ChargeKind != 0 {
		return true
	}
	if rules := glconf.GetSkillRules(source.CfgID); rules != nil {
		for _, tr := range rules.Triggers {
			if EventType(tr.Rule.EventType) == skill.EventAttackFinished {
				return true
			}
		}
	}
	return false
}

// validateDirectEffect 拒绝普通伤害、治疗及状态处理器不会读取的参数。
func validateDirectEffect(e *glconf.BattleSkillEffectCfg, kind pb.EffectType, charge bool) error {
	if e.ExtraChancePermille != 0 {
		return fmt.Errorf("普通效果不支持额外概率")
	}
	if e.ReportType != 0 {
		report := pb.EffectType(e.ReportType)
		if charge {
			if _, ok := DefaultEffectResolver()[report]; !ok || (kind == pb.EffectType_EFFECT_TYPE_DAMAGE && (report == pb.EffectType_EFFECT_TYPE_HEAL || report == pb.EffectType_EFFECT_TYPE_APPLY_STATUS)) {
				return fmt.Errorf("积攒效果的战报类型 %d 无效", e.ReportType)
			}
		} else if report != kind {
			return fmt.Errorf("普通效果的战报类型无效")
		}
	}
	switch kind {
	case pb.EffectType_EFFECT_TYPE_DAMAGE, pb.EffectType_EFFECT_TYPE_HEAL:
		if e.Coefficient == 0 && e.Flat == 0 {
			return fmt.Errorf("缺少效果系数或固定值")
		}
	case pb.EffectType_EFFECT_TYPE_APPLY_STATUS:
		if e.Coefficient != 0 || e.Flat != 0 {
			return fmt.Errorf("附加状态不能同时结算数值")
		}
	}
	return nil
}
