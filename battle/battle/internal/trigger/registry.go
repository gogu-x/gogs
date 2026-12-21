// Package trigger 汇总各事件触发行为包，负责通用事件规则编译、关系与来源过滤、冷却与计数状态。
package trigger

import (
	"fmt"
	"slices"

	"github.com/gogu-x/gogs/battle/battle/internal/skill"
	"github.com/gogu-x/gogs/battle/battle/internal/trigger/onattack"
	"github.com/gogu-x/gogs/battle/battle/internal/trigger/oncritical"
	"github.com/gogu-x/gogs/battle/battle/internal/trigger/ondamaged"
	"github.com/gogu-x/gogs/battle/battle/internal/trigger/ondeath"
	"github.com/gogu-x/gogs/battle/battle/internal/trigger/onheal"
	"github.com/gogu-x/gogs/battle/battle/internal/trigger/onpassive"
	"github.com/gogu-x/gogs/battle/battle/internal/trigger/onstatusapplied"
	"github.com/gogu-x/gogs/glconf"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
)

var eventMatchers = map[skill.EventKind]skill.EventTrigger{
	skill.EventKindAttack:        onattack.Trigger{},
	skill.EventKindDamaged:       ondamaged.Trigger{},
	skill.EventKindCritical:      oncritical.Trigger{},
	skill.EventKindHeal:          onheal.Trigger{},
	skill.EventKindDeath:         ondeath.Trigger{},
	skill.EventKindStatusApplied: onstatusapplied.Trigger{},
	skill.EventKindPassive:       onpassive.Trigger{},
}

// MatchAttack 转发给 onattack 行为包判断有效攻击事件。
func MatchAttack(ctx skill.EventContext, owner skill.EventUnit, relation skill.EventRelation) bool {
	return (onattack.Trigger{}).Match(ctx, owner, relation)
}

// MatchDeath 转发给 ondeath 行为包判断阵亡事件。
func MatchDeath(ctx skill.EventContext, owner skill.EventUnit, relation skill.EventRelation) bool {
	return (ondeath.Trigger{}).Match(ctx, owner, relation)
}

// Condition 是通用事件条件编译所需的只读参数。
type Condition struct {
	Type   skill.ConditionType
	Value  int32
	RefID  int32
	Negate bool
}

type matchContext struct {
	count      int32
	statuses   []skill.EventStatus
	rng        interface{ Permille() int64 }
	lastCoreMS map[int32]int64
	sources    []int32
	nowMS      int64
}

// Rule 同一条触发规则的多个条件组只保留一份事件、来源和冷却配置。
type Rule struct {
	Event          skill.EventKind
	Relation       skill.EventRelation
	SourceSkillIDs []int32
	CooldownMS     int64
	UseCoreCount   bool // 核心前置、后置联动共用同一批目标的触发次数。
	groups         skill.Groups[matchContext]
	countEvents    bool   // 至少一个组要求累计独立事件次数。
	consumeCombo   []bool // 命中对应组后消耗共鸣记录。
}

// EventKind 返回规则监听的事件类型，实现 skill.EventRule。
func (rule Rule) EventKind() skill.EventKind { return rule.Event }

// SourceIDs 返回规则允许的来源技能列表，实现 skill.EventRule。
func (rule Rule) SourceIDs() []int32 { return rule.SourceSkillIDs }

// Valid 检查事件与冷却配置，各条件在添加到组时独立校验。
func (rule Rule) Valid() bool {
	return eventMatchers[rule.Event] != nil && rule.Relation >= skill.RelationSelf && rule.Relation <= skill.RelationEnemy && rule.CooldownMS >= 0 &&
		(rule.Event == skill.EventKindPassive || len(rule.SourceSkillIDs) == 0)
}

// AddGroup 在编译时把一个条件组绑定到独立处理器，维持目标、次数、概率、时间窗口的判定顺序。
func (rule *Rule) AddGroup(conditions ...Condition) error {
	if len(conditions) == 0 {
		return fmt.Errorf("事件条件组不能为空")
	}
	terms := make([]skill.Term[matchContext], 0, len(conditions))
	var period, probability, window skill.Term[matchContext]
	var count bool
	for i, arg := range conditions {
		for _, prior := range conditions[:i] {
			if prior.Type == arg.Type && prior.RefID == arg.RefID {
				return fmt.Errorf("同组事件条件 %d 引用 %d 重复", arg.Type, arg.RefID)
			}
		}
		term := skill.Term[matchContext]{Negate: arg.Negate}
		value, ref := arg.Value, arg.RefID
		switch {
		case arg.Type == skill.ConditionHasStatus && rule.Event == skill.EventKindPassive && value == 0 && skill.ValidControlStatus(pb.StatusType(ref)):
			term.Match = func(c *matchContext) bool {
				return slices.ContainsFunc(c.statuses, func(status skill.EventStatus) bool {
					return status.Kind == pb.StatusType(ref)
				})
			}
			terms = append(terms, term)
		case arg.Type == skill.ConditionSlowed && rule.Event == skill.EventKindPassive && value == 0 && ref == 0:
			term.Match = func(c *matchContext) bool {
				return slices.ContainsFunc(c.statuses, func(status skill.EventStatus) bool {
					return skill.IsSlowedStatus(status.Kind, status.SpeedFlat)
				})
			}
			terms = append(terms, term)
		case arg.Type == skill.ConditionEvery && value > 0 && ref == 0:
			count = value > 1 && !rule.UseCoreCount
			term.Match = func(c *matchContext) bool { return value <= 1 || c.count%value == 0 }
			period = term
		case arg.Type == skill.ConditionChance && value > 0 && value <= 1000 && ref == 0:
			term.Match = func(c *matchContext) bool { return skill.ChanceMatch(value, c.rng) }
			probability = term
		case arg.Type == skill.ConditionComboWindow && rule.Event == skill.EventKindPassive && len(rule.SourceSkillIDs) > 1 && value > 0 && ref == 0:
			term.Match = func(c *matchContext) bool { return matchComboWindow(c.lastCoreMS, c.sources, c.nowMS, int64(value)) }
			window = term
		default:
			return fmt.Errorf("事件条件 %d 与时机不匹配或参数无效", arg.Type)
		}
	}
	for _, term := range []skill.Term[matchContext]{period, probability, window} {
		if term.Match != nil {
			terms = append(terms, term)
		}
	}
	rule.groups = append(rule.groups, terms)
	rule.consumeCombo = append(rule.consumeCombo, window.Match != nil && !window.Negate)
	rule.countEvents = rule.countEvents || count
	return nil
}

// CompileEventConditions 按已排序的组号直接从配置表绑定通用事件条件，同组共享一次计数和冷却。
func CompileEventConditions(cfg *glconf.BattleSkillCfg, rows glconf.SkillTriggerRows, timing skill.EventType, policy skill.CooldownPolicy) (skill.EventRule, error) {
	r := rows.Rule
	rule := Rule{
		Event:          skill.EventKindOf(timing),
		Relation:       skill.EventRelation(r.Relation),
		SourceSkillIDs: slices.Clone(r.SourceSkillIDs),
		UseCoreCount:   timing == skill.EventBeforeCoreDamage || timing == skill.EventAfterCore,
		CooldownMS:     int64(cfg.CooldownMS),
	}
	if policy != skill.CooldownMatch || !rule.Valid() {
		return nil, fmt.Errorf("事件关系、来源或冷却策略无效")
	}
	var group []Condition
	for i, cond := range rows.Conditions {
		if cond == nil || cond.GroupID <= 0 || skill.ConditionScope(cond.Scope) != skill.ScopeTrigger || skill.Compare(cond.Compare) != skill.CompareNone || cond.Negate < 0 || cond.Negate > 1 {
			return nil, fmt.Errorf("第 %d 条事件条件参数无效", i+1)
		}
		kind := skill.ConditionType(cond.ConditionType)
		if kind == skill.ConditionAlways && len(rows.Conditions) == 1 && cond.RefID == 0 && cond.Value == 0 && cond.Negate == 0 {
			return rule, nil
		}
		if (kind == skill.ConditionHasStatus || kind == skill.ConditionSlowed) && timing != skill.EventBeforeCoreDamage {
			return nil, fmt.Errorf("条件 %d 只能在核心伤害前判定目标状态", cond.CfgID)
		}
		group = append(group, Condition{Type: kind, Value: cond.Value, RefID: cond.RefID, Negate: cond.Negate == 1})
		if i+1 < len(rows.Conditions) && rows.Conditions[i+1] != nil && rows.Conditions[i+1].GroupID == cond.GroupID {
			continue
		}
		if err := rule.AddGroup(group...); err != nil {
			return nil, fmt.Errorf("条件组 %d: %w", cond.GroupID, err)
		}
		group = group[:0]
	}
	return rule, nil
}

// matchComboWindow 只读取各来源最近触发时间，窗口终点仍可命中。
func matchComboWindow(last map[int32]int64, sources []int32, nowMS, windowMS int64) bool {
	if len(sources) < 2 {
		return false
	}
	for _, id := range sources {
		if at, ok := last[id]; !ok || nowMS-at > windowMS {
			return false
		}
	}
	return true
}

// State 保存一个单位本场战斗的通用事件触发记录，零值即可使用。
type State struct {
	coreCounts map[int32]int32 // 每个核心被动已触发的次数。
	lastCoreMS map[int32]int64 // 各核心可用于共鸣的最近一次触发时间。
	matches    map[int32]int32 // 各事件被动通过基础条件的累计次数。
	lastFireMS map[int32]int64 // 带冷却的被动上次成功触发的时间。
}

// NewState 创建新的单位触发状态实例，实现 skill.EventState。
func NewState() skill.EventState { return &State{} }

// RecordPassive 每次核心被动触发时记录一次，供所有目标的前置修饰与后置联动共用。
func (s *State) RecordPassive(id int32, nowMS int64) int32 {
	if s.coreCounts == nil {
		s.coreCounts = make(map[int32]int32)
		s.lastCoreMS = make(map[int32]int64)
	}
	s.coreCounts[id]++
	s.lastCoreMS[id] = nowMS
	return s.coreCounts[id]
}

// Match 先更新计数，再检查冷却与各条件组，最后只为命中的组提交触发记录。
func (s *State) Match(id int32, raw skill.EventRule, ctx skill.EventContext, owner skill.EventUnit, nowMS int64, rng interface{ Permille() int64 }) bool {
	var rule Rule
	switch v := raw.(type) {
	case Rule:
		rule = v
	case *Rule:
		if v == nil {
			return false
		}
		rule = *v
	default:
		return false
	}
	matcher := eventMatchers[ctx.Kind]
	if rule.Event != ctx.Kind || matcher == nil || !matcher.Match(ctx, owner, rule.Relation) {
		return false
	}
	if len(rule.SourceSkillIDs) > 0 && !slices.Contains(rule.SourceSkillIDs, ctx.PassiveID) {
		return false
	}
	count := ctx.PassiveCount
	if rule.countEvents {
		if s.matches == nil {
			s.matches = make(map[int32]int32)
		}
		s.matches[id]++
		count = s.matches[id]
	}
	if at, ok := s.lastFireMS[id]; ok && nowMS-at < rule.CooldownMS {
		return false
	}
	if len(rule.groups) != 0 {
		index := rule.groups.Match(&matchContext{
			count: count, statuses: ctx.TargetStatuses, rng: rng,
			lastCoreMS: s.lastCoreMS, sources: rule.SourceSkillIDs, nowMS: nowMS,
		})
		if index < 0 {
			return false
		}
		if rule.consumeCombo[index] {
			for _, source := range rule.SourceSkillIDs {
				delete(s.lastCoreMS, source)
			}
		}
	}
	if rule.CooldownMS > 0 {
		if s.lastFireMS == nil {
			s.lastFireMS = make(map[int32]int64)
		}
		s.lastFireMS[id] = nowMS
	}
	return true
}
