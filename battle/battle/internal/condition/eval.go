// Package condition 统一负责技能条件表的编译、参数校验与只读分组求值。
package condition

import (
	"fmt"
	"slices"

	"github.com/gogu-x/gogs/battle/battle/internal/condition/param"
	"github.com/gogu-x/gogs/battle/battle/internal/skill"
	"github.com/gogu-x/gogs/glconf"
)

type condAction struct {
	pair, targetWindow bool
	protection         int64
}

type condRule struct {
	counter         skill.CounterType
	policy          skill.CooldownPolicy
	filter, trigger skill.Groups[skill.Context]
	actions         []condAction
	castWindow      int64
}

// evaluate 先采集计数，再做只读判定。每条触发规则最多消耗一次机会。
func (r *condRule) evaluate(c skill.Context) bool {
	if r.counter != skill.CounterNone {
		c.AdvanceCounter(r.counter, r.filter.Match(&c) >= 0)
	}
	hit := -1
	if r.policy == skill.CooldownAlways || c.Ready() {
		hit = r.trigger.Match(&c)
	}
	var a condAction
	if hit >= 0 && len(r.actions) > 0 {
		a = r.actions[hit]
	}
	if r.castWindow > 0 {
		c.RecordCast(r.castWindow, a.pair)
	}
	if hit < 0 {
		return false
	}
	if r.policy == skill.CooldownMatch {
		c.Commit()
	}
	if a.protection > 0 {
		c.Protect(a.protection)
	}
	if a.targetWindow {
		c.CloseWindow(true)
	}
	return true
}

// applied 仅当某一步明确报告生效时，才消耗延迟冷却与对应窗口。
func (r *condRule) applied(c skill.Context) {
	c.Commit()
	if r.policy == skill.CooldownWindow {
		c.CloseWindow(false)
	}
}

// Compile 把已按组号排序的条件编译为只读规则，运行时无须查配置或按技能编号分支。
func Compile(timing skill.EventType, policy skill.CooldownPolicy, counter skill.CounterType, rows []*glconf.BattleSkillConditionCfg) (skill.PhaseCondition, error) {
	var out skill.PhaseCondition
	command := timing == skill.EventBasicCommand || timing == skill.EventActiveCommand
	if command {
		if policy != skill.CooldownCast || counter != skill.CounterNone {
			return out, fmt.Errorf("出手规则的冷却或计数方式无效")
		}
	} else if policy < skill.CooldownMatch || policy > skill.CooldownAlways || counter < skill.CounterNone || counter > skill.CounterPerTarget {
		return out, fmt.Errorf("冷却策略 %d 或计数方式 %d 无效", policy, counter)
	}
	r := condRule{policy: policy, counter: counter}
	var trigger, filter []*glconf.BattleSkillConditionCfg
	for _, row := range rows {
		if row == nil {
			return out, fmt.Errorf("条件为空")
		}
		switch skill.ConditionScope(row.Scope) {
		case skill.ScopeTrigger:
			trigger = append(trigger, row)
		case skill.ScopeCounter:
			if counter == skill.CounterNone {
				return out, fmt.Errorf("条件 %d 未指定计数方式", row.CfgID)
			}
			filter = append(filter, row)
		default:
			return out, fmt.Errorf("条件 %d 用途无效", row.CfgID)
		}
	}
	var err error
	if r.filter, err = r.bind(filter, timing); err != nil {
		return out, err
	}
	if r.trigger, err = r.bind(trigger, timing); err != nil {
		return out, err
	}
	if command {
		out.Match = func(c skill.Context) bool { return r.trigger.Match(&c) >= 0 }
		return out, nil
	}
	out.Match = r.evaluate
	if policy == skill.CooldownApplied || policy == skill.CooldownWindow {
		out.OnApplied = r.applied
	}
	return out, nil
}

// CompileCharge 将各组相同的积攒要求提取为一份进度，满值时再按首个目标判断其余条件。
func CompileCharge(rows []*glconf.BattleSkillConditionCfg) (*skill.ChargeRule, skill.PhaseCondition, error) {
	var out skill.PhaseCondition
	var progress *skill.ChargeRule
	var extra []*glconf.BattleSkillConditionCfg
	var last int32
	var charged, hasExtra, unconditional bool
	for _, row := range rows {
		if row == nil || row.GroupID <= 0 || row.GroupID < last || skill.ConditionScope(row.Scope) != skill.ScopeTrigger {
			return nil, out, fmt.Errorf("积攒条件分组或用途错误")
		}
		if last != row.GroupID {
			if last > 0 {
				if !charged {
					return nil, out, fmt.Errorf("组 %d 缺少积攒条件", last)
				}
				unconditional = unconditional || !hasExtra
			}
			last, charged, hasExtra = row.GroupID, false, false
		}
		kind := skill.ConditionType(row.ConditionType)
		if kind != skill.ConditionCharge {
			if kind == skill.ConditionAlways {
				return nil, out, fmt.Errorf("积攒组不应再配置无条件")
			}
			extra = append(extra, row)
			hasExtra = true
			continue
		}
		if charged || row.Value <= 0 || row.RefID <= 0 || skill.Compare(row.Compare) != skill.CompareNone || row.Negate != 0 {
			return nil, out, fmt.Errorf("积攒条件 %d 重复或参数无效", row.CfgID)
		}
		requirement := skill.ChargeRule{Threshold: int64(row.Value), Gain: int64(row.RefID)}
		if progress != nil && *progress != requirement {
			return nil, out, fmt.Errorf("同一触发规则的积攒阈值和增量必须一致")
		}
		progress = &requirement
		charged = true
	}
	if !charged {
		return nil, out, fmt.Errorf("缺少积攒条件")
	}
	var r condRule
	checks, err := r.bind(extra, skill.EventAttackFinished)
	if err != nil {
		return nil, out, err
	}
	if !unconditional && hasExtra {
		out.Match = func(c skill.Context) bool { return checks.Match(&c) >= 0 }
	}
	return progress, out, nil
}

// bind 在各自的用途内独立分组，相同原子条件允许在不同分支中复用。
func (r *condRule) bind(rows []*glconf.BattleSkillConditionCfg, timing skill.EventType) (skill.Groups[skill.Context], error) {
	unitsOnly := timing == skill.EventBasicCommand || timing == skill.EventActiveCommand || timing == skill.EventAttackFinished
	var result skill.Groups[skill.Context]
	var last int32
	seen := make(map[[3]int32]bool)
	for _, row := range rows {
		kind := skill.ConditionType(row.ConditionType)
		def, ok := registry[kind]
		args := param.Args{Ref: row.RefID, Value: int64(row.Value), Compare: skill.Compare(row.Compare)}
		if !ok || unitsOnly && !isUnitCondition(kind) || len(def.events) > 0 && !slices.Contains(def.events, timing) || !def.valid(args) {
			return nil, fmt.Errorf("条件 %d 类型 %d 无效、参数错误或与时机 %d 不符", row.CfgID, kind, timing)
		}
		if row.GroupID <= 0 || row.GroupID < last || row.Negate < 0 || row.Negate > 1 || kind == skill.ConditionAlways && (len(rows) != 1 || row.Negate != 0) {
			return nil, fmt.Errorf("条件 %d 的组合或取反无效", row.CfgID)
		}
		if row.GroupID != last {
			clear(seen)
			last = row.GroupID
			result = append(result, nil)
			if skill.ConditionScope(row.Scope) == skill.ScopeTrigger {
				r.actions = append(r.actions, condAction{})
			}
		}
		key := [3]int32{row.ConditionType, row.RefID, row.Compare}
		if seen[key] {
			return nil, fmt.Errorf("组 %d 内重复条件 %d", last, row.CfgID)
		}
		seen[key] = true
		i := len(result) - 1
		if kind == skill.ConditionCastPair || kind == skill.ConditionProtection {
			if skill.ConditionScope(row.Scope) != skill.ScopeTrigger {
				return nil, fmt.Errorf("条件 %d 不能用于计数筛选", row.CfgID)
			}
			if kind == skill.ConditionCastPair {
				if r.castWindow != 0 && r.castWindow != args.Value {
					return nil, fmt.Errorf("同一规则的配对窗口必须一致")
				}
				r.castWindow = args.Value
			}
		}
		if row.Negate == 0 && skill.ConditionScope(row.Scope) == skill.ScopeTrigger {
			switch kind {
			case skill.ConditionCastPair:
				r.actions[i].pair = true
			case skill.ConditionProtection:
				r.actions[i].protection = args.Value
			case skill.ConditionTargetWindow:
				r.actions[i].targetWindow = true
			}
		}
		result[i] = append(result[i], skill.Term[skill.Context]{
			Match:  func(cp *skill.Context) bool { return def.behavior.Match(*cp, args) },
			Negate: row.Negate == 1,
		})
	}
	return result, nil
}
