// Package trigger 负责判断被动的触发时机、阵营、次数和时间条件。
package trigger

import (
	"slices"

	"github.com/gogu-x/gogs/battle/battle/internal/trigger/chance"
	"github.com/gogu-x/gogs/battle/battle/internal/trigger/combo"
	"github.com/gogu-x/gogs/battle/battle/internal/trigger/cooldown"
	"github.com/gogu-x/gogs/battle/battle/internal/trigger/event"
	"github.com/gogu-x/gogs/battle/battle/internal/trigger/every"
	"github.com/gogu-x/gogs/battle/battle/internal/trigger/onattack"
	"github.com/gogu-x/gogs/battle/battle/internal/trigger/oncritical"
	"github.com/gogu-x/gogs/battle/battle/internal/trigger/ondamaged"
	"github.com/gogu-x/gogs/battle/battle/internal/trigger/ondeath"
	"github.com/gogu-x/gogs/battle/battle/internal/trigger/onheal"
	"github.com/gogu-x/gogs/battle/battle/internal/trigger/onpassive"
	"github.com/gogu-x/gogs/battle/battle/internal/trigger/onstatusapplied"
)

// conditions 按事件类型找到对应的判断函数，由它决定检查发起者还是接受者。
var conditions = map[event.Kind]func(event.Context, event.Unit, event.Relation) bool{
	event.Attack:        onattack.Match,
	event.Damaged:       ondamaged.Match,
	event.Critical:      oncritical.Match,
	event.Heal:          onheal.Match,
	event.Death:         ondeath.Match,
	event.StatusApplied: onstatusapplied.Match,
	event.Passive:       onpassive.Match,
}

// Rule 是开战前按被动配置编译的条件，所有可变计数都属于持有者。
type Rule struct {
	Event               event.Kind     // 要监听的战斗事件。
	Relation            event.Relation // 事件中的单位与被动持有者需要满足的关系。
	SourcePassiveIDs    []int32        // 允许触发本效果的核心被动编号，留空表示不限来源。
	EveryN              int32          // 每第几次触发，0 和 1 都表示每次判断。
	UseCoreCount        bool           // 为真时沿用核心被动的累计次数，否则按本被动匹配的事件计数。
	RequireTargetDebuff bool           // 是否要求目标已经被减速、眩晕或沉默。
	ComboWindowMS       int64          // 多个核心被动达成共鸣的时间窗口，单位为毫秒。
	ChancePermille      int32          // 触发概率，单位为千分比，0 表示默认必定触发。
	CooldownMS          int64          // 成功触发后需要等待的毫秒数。
}

// Valid 校验引擎可执行的事件类型、关系和通用条件。
func (rule Rule) Valid() bool {
	// 事件必须已注册对应的判断函数。
	if conditions[rule.Event] == nil {
		return false
	}

	// 关系编号从“自身”开始，未指定关系的规则无效。
	if rule.Relation < event.Self {
		return false
	}
	// “敌方”是当前支持的最大关系编号。
	if rule.Relation > event.Enemy {
		return false
	}

	// 触发周期允许为 0，但不能为负数。
	if rule.EveryN < 0 {
		return false
	}

	// 触发概率允许为 0，负数无效。
	if rule.ChancePermille < 0 {
		return false
	}
	// 千分比上限为 1000，对应百分之百触发。
	if rule.ChancePermille > 1000 {
		return false
	}

	// 冷却时长不能为负数，0 表示无需等待。
	if rule.CooldownMS < 0 {
		return false
	}
	// 共鸣窗口不能为负数，0 表示跳过共鸣检查。
	if rule.ComboWindowMS < 0 {
		return false
	}
	return true
}

// State 保存一个单位本场战斗的触发记录，零值即可使用。
type State struct {
	coreCounts map[int32]int32 // 每个核心被动已触发的次数。
	lastCoreMS map[int32]int64 // 各核心可用于共鸣的最近一次触发时间。
	matches    map[int32]int32 // 各事件被动通过基础条件的累计次数。
	lastFireMS map[int32]int64 // 带冷却的被动上次成功触发的时间。
}

// RecordPassive 每次核心被动触发时记录一次，供所有目标的前置修饰与后置联动共用。
func (s *State) RecordPassive(id int32, nowMS int64) int32 {
	// 该单位首次触发核心被动时，才创建计数和共鸣时间记录。
	if s.coreCounts == nil {
		s.coreCounts = make(map[int32]int32)
		s.lastCoreMS = make(map[int32]int64)
	}
	s.coreCounts[id]++
	s.lastCoreMS[id] = nowMS
	return s.coreCounts[id]
}

// Match 先判断事件和来源，再检查次数、冷却和概率，命中共鸣时只消耗时间记录。
func (s *State) Match(id int32, rule Rule, ctx event.Context, owner event.Unit, nowMS int64, rng interface{ Permille() int64 }) bool {
	// 当前事件必须是这条被动监听的事件。
	if rule.Event != ctx.Kind {
		return false
	}

	match := conditions[ctx.Kind]
	// 找不到事件对应的判断函数时，跳过本次触发。
	if match == nil {
		return false
	}
	// 检查事件本身和单位关系，例如“敌方回血”要确认实际回血的是敌人。
	if !match(ctx, owner, rule.Relation) {
		return false
	}

	// 只有要求目标带负面状态的被动才检查这一项。
	if rule.RequireTargetDebuff {
		// 例如碎冰要求这个目标在本次冰爆前就已被减速、眩晕或沉默。
		if !ctx.TargetDebuffed {
			return false
		}
	}

	// 配置了来源列表时，只响应指定的核心被动。
	if len(rule.SourcePassiveIDs) > 0 {
		// 例如凝霜只响应冰爆，天雷触发时直接跳过。
		if !slices.Contains(rule.SourcePassiveIDs, ctx.PassiveID) {
			return false
		}
	}

	// 默认沿用核心被动的触发次数，同一次群攻的多个目标共用这个次数。
	count := ctx.PassiveCount
	// 每次都能触发的规则无需维护独立计数。
	if rule.EveryN > 1 {
		// 不使用核心次数时，按当前被动匹配到的事件计数，先计数再检查冷却和概率。
		if !rule.UseCoreCount {
			// 首次需要独立计数时，才为这个单位创建记录。
			if s.matches == nil {
				s.matches = make(map[int32]int32)
			}
			s.matches[id]++
			count = s.matches[id]
		}
	}

	// 检查是否轮到本次触发，例如九霄劫只强化偶数次天雷。
	if !every.Match(count, rule.EveryN) {
		return false
	}

	// 冷却期间直接跳过，避免消耗随机数。
	if !cooldown.Ready(s.lastFireMS, id, nowMS, rule.CooldownMS) {
		return false
	}

	// 概率判定失败时保留共鸣记录，也不开始新的冷却。
	if !chance.Match(rule.ChancePermille, rng) {
		return false
	}

	// 只有配置了时间窗口的被动才要求多个核心共鸣。
	if rule.ComboWindowMS > 0 {
		// 核心未全部在窗口内触发时，保留时间记录等待下一次配对。
		if !combo.Consume(s.lastCoreMS, rule.SourcePassiveIDs, nowMS, rule.ComboWindowMS) {
			return false
		}
	}

	// 所有条件都通过后，才为带冷却的被动记录本次触发时间。
	if rule.CooldownMS > 0 {
		// 该单位首次触发带冷却的被动时才创建记录。
		if s.lastFireMS == nil {
			s.lastFireMS = make(map[int32]int64)
		}
		s.lastFireMS[id] = nowMS
	}
	return true
}
