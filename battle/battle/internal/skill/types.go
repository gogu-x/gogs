package skill

import (
	"fmt"
	"math"
	"math/bits"

	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
)

// EventKind 表示战斗结算事件，由技能触发时机通过 EventKindOf 映射。
type EventKind int32

const (
	EventKindAttack        EventKind = iota + 1 // 一次行动结算完所有目标，且至少有一次有效命中。
	EventKindDamaged                            // 目标实际受到伤害。
	EventKindCritical                           // 攻击者打出暴击并造成伤害。
	EventKindHeal                               // 目标实际恢复生命。
	EventKindDeath                              // 目标的生命从正数降到零。
	EventKindStatusApplied                      // 目标获得或刷新状态。
	EventKindPassive                            // 核心被动触发。
)

// EventKindOf 将通用触发时机转换为结算事件。指令、积攒以及同步阶段返回 0。
func EventKindOf(t EventType) EventKind {
	switch t {
	case EventAfterAttack:
		return EventKindAttack
	case EventAfterDamage:
		return EventKindDamaged
	case EventAfterCritical:
		return EventKindCritical
	case EventAfterHeal:
		return EventKindHeal
	case EventAfterDeath:
		return EventKindDeath
	case EventAfterStatus:
		return EventKindStatusApplied
	case EventAfterCoreTrigger, EventBeforeCoreDamage, EventAfterCore:
		return EventKindPassive
	default:
		return 0
	}
}

// EventRelation 表示事件中的单位相对于被动持有者的关系。
type EventRelation int32

const (
	RelationSelf  EventRelation = iota + 1 // 被动持有者自己。
	RelationAlly                           // 同阵营的其他单位。
	RelationEnemy                          // 敌对阵营的单位。
)

// EventUnit 只保留事件发生时的实例编号和阵营。
type EventUnit struct {
	ID   string
	Team pb.BattleTeam
}

// Matches 判断事件中的单位 subject 与被动持有者 owner 是否符合指定关系。
func (r EventRelation) Matches(owner, subject EventUnit) bool {
	if owner.ID == "" || subject.ID == "" {
		return false
	}
	switch r {
	case RelationSelf:
		return owner.ID == subject.ID
	case RelationAlly:
		return owner.Team == subject.Team && owner.ID != subject.ID
	case RelationEnemy:
		return owner.Team != subject.Team
	default:
		return false
	}
}

// EventStatus 保存核心伤害判定所需的目标状态，不引用可变的战斗单位。
type EventStatus struct {
	Kind      pb.StatusType
	SpeedFlat int64
}

// EventContext 在结算点记录事件。一次攻击可命中多名目标，单次伤害或治疗只记录实际生命变化。
type EventContext struct {
	Kind           EventKind     // 本次发生的事件，如攻击、受伤或回血。
	Source         EventUnit     // 发起事件的单位，如攻击者或施加状态的单位。
	Target         EventUnit     // 接受效果的单位，如受伤者或接受治疗的单位。
	SkillID        string        // 产生本次事件的技能编号。
	StatusID       string        // 关联的状态编号，如持续伤害的来源状态。
	Amount         int64         // 实际扣除或恢复的生命值，两者都用正数表示。
	TargetHP       int64         // 本次结算后的生命值，后续被动改变血量不会影响这个快照。
	TargetMaxHP    int64         // 本次结算时目标的生命上限。
	Critical       bool          // 本次伤害是否暴击。
	Hits           int           // 原技能在本次行动中实际造成普通伤害的目标数量。
	PassiveID      int32         // 本次触发的核心被动编号。
	PassiveCount   int32         // 持有者在本场战斗中触发该核心被动的累计次数。
	TargetStatuses []EventStatus // 核心伤害结算前目标的状态。
}

// PassiveStage 区分同一被动在多个时点执行时的阶段。
type PassiveStage uint8

const (
	PhaseDefault   PassiveStage = iota
	PhaseBeforeHit              // 普攻实际扣血前。
	PhaseConfirmed              // 已确认实际命中。
	PhaseAfterHit               // 当前目标的所有伤害段已结算。
	PhaseRecord                 // 记录本次直接伤害。
	PhasePeriodic               // 状态周期结算。
	PhaseExpired                // 自然到期。
	PhaseDied                   // 附有状态的单位死亡。
	PhaseHealing                // 受疗量修正。
)

// StatusBonus 表示限时状态参与的计算环节，系数或固定值由效果处理器写入。
type StatusBonus uint8

const (
	NoBonus               StatusBonus = iota
	BasicDamageBonus                  // 下一次普攻增伤。
	DirectDamageReduction             // 直接受击减伤。
	HealingBonus                      // 受疗加成。
	ControlImmunity                   // 免疫眩晕和沉默。
	NextBasicFlat                     // 下一次普攻附加固定伤害。
	NextBasicAttack                   // 下一次普攻追加独立攻击。
	NextSkillAttack                   // 下一次主动技能追加独立攻击。
)

// AttributeModifier 表示状态提供的属性固定值修正。
type AttributeModifier struct {
	AttackFlat  int64
	DefenseFlat int64
	SpeedFlat   int64
}

// UnitView 是目标选择器和效果计算使用的只读单位快照。
type UnitView struct {
	ID       string
	Team     pb.BattleTeam
	Position int32
	HP       int64
	MaxHP    int64
	Attack   int64
	Defense  int64
	Alive    bool
}

// TargetQuery 封装目标选择所需的施法者、全场单位和规则。
type TargetQuery struct {
	Actor UnitView
	Units []UnitView
	Rule  pb.TargetRule
}

// ActionConfig 是效果表一行编译后的专属参数，所有通用效果共用。
type ActionConfig struct {
	Params map[ParamKey]int64 // 按 param_keys 的名字索引的 params。
}

// NewActionConfig 按参数名组装专属参数，名字为空、重复或与数值个数不符时返回错误。
func NewActionConfig(keys []string, values []int64) (*ActionConfig, error) {
	if len(keys) != len(values) {
		return nil, fmt.Errorf("参数名 %d 个，数值 %d 个", len(keys), len(values))
	}
	cfg := &ActionConfig{Params: make(map[ParamKey]int64, len(keys))}
	for i, raw := range keys {
		key := ParamKey(raw)
		if _, dup := cfg.Params[key]; key == "" || dup {
			return nil, fmt.Errorf("参数名 %q 为空或重复", raw)
		}
		cfg.Params[key] = values[i]
	}
	return cfg, nil
}

// Param 按参数键读取专属参数，键已在 Check 中校验过。
func (cfg *ActionConfig) Param(name ParamKey) int64 { return cfg.Params[name] }

// Has 判断专属参数中是否配置了指定参数键。
func (cfg *ActionConfig) Has(name ParamKey) bool {
	_, ok := cfg.Params[name]
	return ok
}

// Optional 按参数键读取可选专属参数，未配置时返回默认值。
func (cfg *ActionConfig) Optional(name ParamKey, def int64) int64 {
	if v, ok := cfg.Params[name]; ok {
		return v
	}
	return def
}

// Require 要求参数恰好为给定的参数键集合，供各效果的 Check 使用。
func (cfg *ActionConfig) Require(names ...ParamKey) error {
	if len(cfg.Params) != len(names) {
		return fmt.Errorf("参数应为 %v", names)
	}
	for _, name := range names {
		if _, ok := cfg.Params[name]; !ok {
			return fmt.Errorf("缺少参数 %s，参数应为 %v", name, names)
		}
	}
	return nil
}

// Allow 要求所有必填参数存在，且不允许出现必填和可选集合之外的参数键。
func (cfg *ActionConfig) Allow(required, optional []ParamKey) error {
	for _, name := range required {
		if _, ok := cfg.Params[name]; !ok {
			return fmt.Errorf("缺少参数 %s，必填 %v，可选 %v", name, required, optional)
		}
	}
	for name := range cfg.Params {
		if !containsKey(required, name) && !containsKey(optional, name) {
			return fmt.Errorf("未知参数 %s，必填 %v，可选 %v", name, required, optional)
		}
	}
	return nil
}

func containsKey(list []ParamKey, target ParamKey) bool {
	for _, item := range list {
		if item == target {
			return true
		}
	}
	return false
}

// ChargeRule 描述每个有效命中的增量和一次触发阈值。
type ChargeRule struct {
	Threshold int64
	Gain      int64
}

// Match 判断积攒是否已满，不消耗进度。
func (r ChargeRule) Match(current int64) bool { return current >= r.Threshold }

// ChargeAdd 按有效命中数逐次累加，满值截断，避免乘法溢出及本次多余命中带到下一轮。
func ChargeAdd(current, threshold, gain int64, hits int) int64 {
	for i := 0; i < hits && current < threshold; i++ {
		current += min(gain, threshold-current)
	}
	return current
}

// ChanceMatch 未配置概率或必定触发时不消耗随机数。
func ChanceMatch(permille int32, rng interface{ Permille() int64 }) bool {
	return permille == 0 || permille == 1000 || rng.Permille() < int64(permille)
}

// ScalePermille 按千分比向下取整，防止大额伤害乘法溢出。
func ScalePermille(value, permille int64) int64 {
	if value <= 0 || permille <= 0 {
		return 0
	}
	hi, lo := bits.Mul64(uint64(value), uint64(permille))
	if hi >= 500 {
		return math.MaxInt64
	}
	q, _ := bits.Div64(hi, lo, 1000)
	return int64(q)
}

// CompareRatio 比较两个非负分数，避免按百分比取整后阈值和排序失真。
func CompareRatio(x, a, y, c int64) int {
	h, l := bits.Mul64(uint64(x), uint64(c))
	k, m := bits.Mul64(uint64(y), uint64(a))
	if h < k || h == k && l < m {
		return -1
	}
	if h == k && l == m {
		return 0
	}
	return 1
}

// ValidControlStatus 判断条件表能引用的控制状态类型。
func ValidControlStatus(kind pb.StatusType) bool {
	return kind == pb.StatusType_STATUS_TYPE_STUN || kind == pb.StatusType_STATUS_TYPE_SILENCE
}

// IsSlowedStatus 仅识别速度修正为负数的属性状态。
func IsSlowedStatus(kind pb.StatusType, speedFlat int64) bool {
	return kind == pb.StatusType_STATUS_TYPE_ATTRIBUTE_MODIFIER && speedFlat < 0
}

// DeferredDamage 保存暂缓伤害的原始量、剩余跳数与已抵消次数。
type DeferredDamage struct {
	Original  int64
	Ticks     int64
	Cancelled int64
}

// AuraState 由效果模块维护实例专有数据，声明死亡联动前是否需要摘除该实例。
type AuraState interface {
	RemoveOnDeath() bool
}

// MarkRecord 保存归墟与破界共用的单次印记记录，续期时随新状态重新创建。
type MarkRecord struct {
	Damage       int64
	OwnHits      int64
	Contributors map[Unit]bool
	CapRatio     int64 // 破界达标后保持上限，后续队伍人数变化不撤销。
}

// RemoveOnDeath 在目标死亡时先摘除印记，避免转移引发的连锁死亡再次结算。
func (*MarkRecord) RemoveOnDeath() bool { return true }
