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
	if (command != skill.EventNone && (commands != 1 || len(rows.Triggers) != 1)) || cores > 1 || (cfg.ChargeKind != 0) != (cores == 1) {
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
		if kind == skill.EventKindPassive && source.ChargeKind == 0 {
			return out, fmt.Errorf("来源技能 %d 未定义积攒类型", id)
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
		TargetRule: pb.TargetRule(e.TargetRule), StatusTargetRule: pb.TargetRule(e.StatusTargetRule), ExtraChancePermille: e.ExtraChancePermille}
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
	if timing == skill.EventAttackFinished {
		if !validCharge(effect, e, step.TargetRule) || cfg.ChargeKind != e.ReportType {
			return step, fmt.Errorf("积攒效果与主表不符")
		}
		step.Direct = &EffectConfig{Kind: step.ReportType, CoefficientPermille: int64(e.Coefficient)}
		return step, nil
	}
	command := timing == skill.EventBasicCommand || timing == skill.EventActiveCommand
	if !command && EventKindOf(timing) == 0 {
		return compilePhase(timing, effect, e, step)
	}
	if len(e.Params) > 0 || e.ParamKeys != "" || step.TargetRule < 1 || step.TargetRule > 4 || step.StatusTargetRule < 1 || step.StatusTargetRule > 4 {
		return step, fmt.Errorf("普通效果参数或选取规则无效")
	}
	if def, ok := c.effectDefinitions[effect]; ok {
		if timing == skill.EventBeforeCoreDamage || def.RequiresStatus != (step.Status != nil) || command && step.TargetRule != pb.TargetRule(cfg.TargetRule) {
			return step, fmt.Errorf("效果与触发时点或状态不符")
		}
		if err := validateDirectEffect(e, def.Kind); err != nil {
			return step, err
		}
		kind := EventKindOf(timing)
		if e.ValueBasis < 0 || e.ValueBasis > 2 || e.ValueBasis != 0 && (command || def.Kind != pb.EffectType_EFFECT_TYPE_HEAL || e.Flat != 0) ||
			e.ValueBasis == 1 && kind != skill.EventKindDamaged && kind != skill.EventKindCritical && kind != skill.EventKindHeal && kind != skill.EventKindDeath {
			return step, fmt.Errorf("治疗基数与事件不符")
		}
		step.Direct = &EffectConfig{Kind: def.Kind, CoefficientPermille: int64(e.Coefficient), Flat: e.Flat, Status: step.Status}
		if step.Status != nil {
			step.Direct.StatusID = step.Status.ID
		}
		if !command {
			step.Handler = EventEffect(e.ValueBasis == 1, e.ValueBasis == 2)
		}
		return step, nil
	}
	core, ok := LookupCoreEffect(effect)
	if !ok || timing != core.Timing || len(rows.Rule.SourceSkillIDs) == 0 {
		return step, fmt.Errorf("处理器未注册或触发时点无效")
	}
	if err := validateCoreEffect(effect, e, len(rows.Rule.SourceSkillIDs)); err != nil {
		return step, err
	}
	step.Handler = core.Handler
	switch effect {
	case skill.EffectIceArmor:
		step.HealCoefficientPermille = int64(e.Coefficient)
	case skill.EffectFrostLink:
		step.BonusChargeGain = e.Flat
	case skill.EffectIcicle, skill.EffectFrostThunder:
		step.DamageCoefficientPermille = int64(e.Coefficient)
	case skill.EffectShatter, skill.EffectNineThunder:
		step.BonusDamagePermille = int64(e.Coefficient)
	}
	return step, nil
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

// compilePhase 预先检查同步结算需要的上下文与参数，不在战中通过技能编号分支。
func compilePhase(timing EventType, effect EffectType, e *glconf.BattleSkillEffectCfg, step SkillStep) (SkillStep, error) {
	if action := LookupAction(effect); action != nil {
		return compileAction(action, e, step)
	}
	if effect == skill.EffectOpenWindow && (len(e.Params) != 2 || e.Params[1] < 1 || e.Params[1] > 2) {
		return step, fmt.Errorf("窗口范围无效")
	}
	if !ValidPhase(effect, e.ParamKeys, timing, len(e.Params)) {
		return step, fmt.Errorf("未知阶段、事件上下文不符或参数布局错误")
	}
	for _, v := range e.Params {
		if v <= 0 {
			return step, fmt.Errorf("专属参数必须为正数")
		}
		step.Params = append(step.Params, int64(v))
	}
	step.Handler = LookupPhaseEffect(effect)
	if step.Handler == nil {
		return step, fmt.Errorf("阶段效果未注册")
	}
	return step, nil
}

// compileAction 绑定通用效果：作用对象只取效果行自己的 target_rule（0 为当前目标），参数由效果按名字校验。
func compileAction(action Action, e *glconf.BattleSkillEffectCfg, step SkillStep) (SkillStep, error) {
	if e.TargetRule < 0 || e.TargetRule > int32(pb.TargetRule_TARGET_RULE_SELF) || e.StatusID != 0 || e.Coefficient != 0 || e.Flat != 0 || e.ValueBasis != 0 || e.ExtraChancePermille != 0 {
		return step, fmt.Errorf("通用效果的目标规则无效或填写了不读取的字段")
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
	if err := action.Check(cfg); err != nil {
		return step, err
	}
	step.TargetRule, step.Action, step.Config = pb.TargetRule(e.TargetRule), action, cfg
	return step, nil
}

// validCharge 确保核心类型、目标与达标伤害一致。积攒阈值和增量由条件表校验。
func validCharge(effect EffectType, e *glconf.BattleSkillEffectCfg, target pb.TargetRule) bool {
	if target != pb.TargetRule_TARGET_RULE_ENEMY_SINGLE && target != pb.TargetRule_TARGET_RULE_ENEMY_ALL {
		return false
	}
	if e.Coefficient <= 0 || e.Flat != 0 || e.StatusID != 0 || e.ValueBasis != 0 || e.ParamKeys != "" || len(e.Params) != 0 || e.ExtraChancePermille != 0 {
		return false
	}
	switch effect {
	case skill.EffectIceBurst:
		return pb.EffectType(e.ReportType) == pb.EffectType_EFFECT_TYPE_ICE_BURST
	case skill.EffectThunder:
		return pb.EffectType(e.ReportType) == pb.EffectType_EFFECT_TYPE_THUNDER
	default:
		return false
	}
}

// validateDirectEffect 拒绝普通伤害、治疗及状态处理器不会读取的参数。
func validateDirectEffect(e *glconf.BattleSkillEffectCfg, kind pb.EffectType) error {
	if e.ReportType != 0 && pb.EffectType(e.ReportType) != kind || e.ExtraChancePermille != 0 {
		return fmt.Errorf("普通效果的战报类型或额外概率无效")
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

// validateCoreEffect 按独立处理器的实际输入检查核心联动，不依赖技能编号。
func validateCoreEffect(effect EffectType, e *glconf.BattleSkillEffectCfg, sources int) error {
	var needsStatus, needsValue bool
	switch effect {
	case skill.EffectFrost, skill.EffectShock, skill.EffectThunderHaste, skill.EffectThunderSilence:
		needsStatus = true
	case skill.EffectFrostThunder, skill.EffectIceArmor:
		needsStatus, needsValue = true, true
	case skill.EffectIcicle, skill.EffectNineThunder, skill.EffectShatter:
		needsValue = true
	case skill.EffectFrostLink:
		if e.Flat <= 0 || sources < 2 {
			return fmt.Errorf("关联充能需要正增量和至少两个来源")
		}
	}
	if (e.StatusID > 0) != needsStatus || (e.Coefficient > 0) != needsValue || e.ValueBasis != 0 ||
		effect != skill.EffectFrostLink && (e.Flat != 0 || e.ExtraChancePermille != 0) {
		return fmt.Errorf("状态、效果系数或充能参数与处理器不符")
	}
	return nil
}
