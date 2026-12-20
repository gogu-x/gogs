package engine

import (
	"fmt"

	"github.com/gogu-x/gogs/battle/battle/internal/trigger"
	"github.com/gogu-x/gogs/battle/battle/internal/trigger/charge"
	"github.com/gogu-x/gogs/battle/robot/strategy"

	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
)

// AttributeModifier contains flat changes contributed by active statuses.
type AttributeModifier struct {
	AttackFlat  int64
	DefenseFlat int64
	SpeedFlat   int64
}

// StatusConfig 表示状态配置，持续毫秒数与持续回合数只能选择一种。
type StatusConfig struct {
	jade          *jadeAura         // 魂玉状态的本场数据，独立于配置表和角色存档。
	ID            string            // 状态配置编号。
	Kind          pb.StatusType     // 状态类型。
	DurationTurns int               // 持续行动回合数。
	DurationMS    int64             // 持续毫秒数，为零时使用回合模式。
	IntervalMS    int64             // 限时持续伤害或治疗的生效间隔毫秒数。
	Potency       int64             // 单次周期效果数值。
	Modifier      AttributeModifier // 属性修正值。
}

// EffectConfig contains the resolved runtime data for one skill effect.
type EffectConfig struct {
	Kind                pb.EffectType
	CoefficientPermille int64
	Flat                int64
	StatusID            string
	Status              *StatusConfig
}

// SkillConfig 表示运行时技能配置。
type SkillConfig struct {
	WindupMS          int64 // 可格挡重击从锁定单个目标到命中的毫秒数，为零表示即时技能。
	ID                string
	InitialCooldownMS int64 // 从本单位入场起至首次可释放的毫秒数。
	CooldownMS        int64 // 成功释放后至再次可释放的毫秒数。
	TargetRule        pb.TargetRule
	Effects           []EffectConfig
	Charges           []ChargeEffectConfig // 本技能每次有效命中对出手单位积攒值的贡献。
}

// ChargeEffectConfig 表示一次有效命中对出手单位积攒值的贡献和满值效果。
type ChargeEffectConfig struct {
	PassiveID     int32         // 通用被动配置编号，技能自带积攒效果时为零。
	Kind          pb.EffectType // 冰爆或天雷效果类型。
	Condition     charge.Rule   // 自身攻击命中时的积攒、阈值及触发条件。
	TargetRule    pb.TargetRule // 满值效果的目标规则；未指定时为敌方全体。
	TriggerEffect EffectConfig  // 积攒满值时执行的效果配置。
}

// PassiveConfig 将触发条件和独立的效果处理器绑定到被动编号。
type PassiveConfig struct {
	jade      *jadeEffect    // 魂玉专用事件使用单独的结算阶段。
	ID        int32          // 通用被动配置编号。
	Condition trigger.Rule   // 事件、来源、次数及时间限制。
	Handler   PassiveHandler `json:"-"` // 开战时绑定的效果处理器。

	EffectType                pb.EffectType // 追加伤害使用的战报类型。
	TargetRule                pb.TargetRule // 伤害或治疗的目标规则。
	DamageCoefficientPermille int64         // 额外伤害系数，千分比。
	BonusDamagePermille       int64         // 核心伤害追加系数，千分比。
	HealCoefficientPermille   int64         // 治疗系数，千分比。
	Status                    *StatusConfig // 附加状态配置。
	StatusTargetRule          pb.TargetRule // 附加状态目标规则。
	BonusChargeGain           int64         // 为另一核心补充的积攒值。
	ExtraChancePermille       int32         // 额外增加一个目标或一点积攒值的概率，零为不追加。
}

// UnitConfig 表示 BattleActor 已从 glconf 还原的运行时单位。
type UnitConfig struct {
	GuardEnabled    bool            // 玩法是否授予该玩家单位独立架势动作。
	OwnerUID        uint64          // 玩家控制者编号，怪物为零。
	CastRules       []strategy.Rule // 本单位按配置顺序执行的条件施法规则。
	RobotFirstDelay int64           // 机器人首次决策距开战的毫秒数。
	RobotSequence   []string        // 机器人按顺序循环使用的技能编号。
	InstanceID      string
	Team            pb.BattleTeam
	Position        int32
	MaxHP           int64
	Attack          int64
	Defense         int64
	Speed           int64
	Boss            bool            // 首领战或秘境首领点的主怪。
	DamageModifiers DamageModifiers // 吸血和条件伤害加成，单位为千分比。
	BasicSkill      SkillConfig
	ActiveSkills    []SkillConfig
	CarriedItems    []*pb.BattleCarriedItem
	InitialStatus   []StatusConfig

	PassiveCharges   []ChargeEffectConfig // 该角色携带的通用积攒类被动效果。
	PassiveSynergies []PassiveConfig      // 按携带顺序执行的事件被动。

	CultivationRealmID int32 // 玩家或怪物的入场境界，仅用于展示，未配置时为零。
}

// Rules 表示 BattleActor 已从 glconf 读取的本场规则。
type Rules struct {
	ATBThreshold           int64
	MaxDurationMS          int64 // 从开场起算的战斗时长上限（毫秒）。
	DamageVariancePermille int64
	CritChancePermille     int64
	CritMultiplierPermille int64
}

// Setup 是 Engine 的完整纯运行时输入。
type Setup struct {
	BattleID string
	// BattleType 只做透传：引擎的模拟与战斗类型无关，但结果里必须带上它 ——
	// Game 结算要按类型分发，战报重投也要能知道原来打的是什么。
	BattleType pb.BattleType
	Seed       uint64
	Rules      Rules
	Units      []UnitConfig
	Strategies Strategies
}

// Result 是确定性战斗的运行结果。
type Result struct {
	BattleID   string                 `json:"battle_id"`
	BattleType pb.BattleType          `json:"battle_type"`
	Outcome    pb.BattleOutcome       `json:"outcome"`
	ElapsedMs  int64                  `json:"elapsed_ms"`
	Units      []*pb.BattleUnitResult `json:"units"`
	Events     []*pb.BattleEvent      `json:"events"`
	Checksum   string                 `json:"checksum"`
}

// validate 校验战斗初始化参数。
func (s Setup) validate() error {
	if s.BattleID == "" {
		return invalid("battle_id", "required")
	}
	if s.Rules.ATBThreshold <= 0 {
		return invalid("atb_threshold", "must be positive")
	}
	if s.Rules.MaxDurationMS < 0 {
		return invalid("max_duration_ms", "cannot be negative")
	}
	if len(s.Units) < 2 {
		return invalid("units", "at least two units required")
	}
	teams := make(map[pb.BattleTeam]bool)
	ids := make(map[string]struct{}, len(s.Units))
	for _, unit := range s.Units {
		if unit.InstanceID == "" {
			return invalid("unit.instance_id", "required")
		}
		if _, exists := ids[unit.InstanceID]; exists {
			return invalid("unit.instance_id", fmt.Sprintf("duplicate %q", unit.InstanceID))
		}
		ids[unit.InstanceID] = struct{}{}
		if unit.Team != pb.BattleTeam_BATTLE_TEAM_ATTACKER && unit.Team != pb.BattleTeam_BATTLE_TEAM_DEFENDER {
			return invalid("unit.team", "must be attacker or defender")
		}
		teams[unit.Team] = true
		if unit.MaxHP <= 0 || unit.Speed <= 0 {
			return invalid("unit.attributes", "max hp and speed must be positive")
		}
		if !unit.DamageModifiers.Valid() {
			return invalid("unit.damage_modifiers", "invalid permille values")
		}
		if unit.BasicSkill.ID == "" {
			return invalid("unit.basic_skill", "required")
		}
		allSkills := append([]SkillConfig{unit.BasicSkill}, unit.ActiveSkills...)
		for _, status := range unit.InitialStatus {
			if err := status.Validate(); err != nil {
				return err
			}
		}
		thresholds := make(map[pb.EffectType]int64)
		seenPassive := make(map[pb.EffectType]bool)
		for _, charge := range unit.PassiveCharges {
			if err := validateChargeEffect(charge); err != nil {
				return err
			}
			if seenPassive[charge.Kind] {
				return invalid("unit.passive_charge.kind", "duplicate kind")
			}
			seenPassive[charge.Kind] = true
			thresholds[charge.Kind] = charge.Condition.Threshold
		}
		for _, cfg := range unit.PassiveSynergies {
			if cfg.jade != nil {
				continue
			}
			if !cfg.Condition.Valid() {
				return invalid("unit.passive.condition", fmt.Sprintf("invalid condition for id=%d", cfg.ID))
			}
			if cfg.Handler.Modify == nil && cfg.Handler.Trigger == nil {
				return invalid("unit.passive_synergy", fmt.Sprintf("missing handler for id=%d", cfg.ID))
			}
		}
		for _, skill := range allSkills {
			if skill.InitialCooldownMS < 0 || skill.CooldownMS < 0 {
				return invalid("unit.skill.cooldown", "cannot be negative")
			}
			for _, effect := range skill.Effects {
				if effect.Status != nil {
					if err := effect.Status.Validate(); err != nil {
						return err
					}
				}
			}
			if len(skill.Charges) > 0 {
				hasDamage := false
				for _, effect := range skill.Effects {
					if effect.Kind == pb.EffectType_EFFECT_TYPE_DAMAGE {
						hasDamage = true
						break
					}
				}
				if !hasDamage {
					return invalid("unit.skill.charge", "charged skill requires a damage effect")
				}
			}
			seenCharges := make(map[pb.EffectType]bool)
			for _, charge := range skill.Charges {
				kind, threshold := charge.Kind, charge.Condition.Threshold
				if err := validateChargeEffect(charge); err != nil {
					return err
				}
				if seenCharges[kind] {
					return invalid("unit.skill.charge.kind", "duplicate kind in one skill")
				}
				seenCharges[kind] = true
				if existing := thresholds[kind]; existing != 0 && existing != threshold {
					return invalid("unit.skill.charge.threshold", "same kind must share one threshold per unit")
				}
				thresholds[kind] = threshold
			}
		}
	}
	if !teams[pb.BattleTeam_BATTLE_TEAM_ATTACKER] || !teams[pb.BattleTeam_BATTLE_TEAM_DEFENDER] {
		return invalid("units", "both teams required")
	}
	return nil
}

// validateChargeEffect 校验积攒效果的类型、阈值及增量。
func validateChargeEffect(charge ChargeEffectConfig) error {
	if charge.Kind != pb.EffectType_EFFECT_TYPE_ICE_BURST && charge.Kind != pb.EffectType_EFFECT_TYPE_THUNDER {
		return invalid("unit.charge.kind", "must be ice burst or thunder")
	}
	rule := charge.Condition
	if rule.Threshold <= 0 || rule.Gain < 0 || (!rule.Trigger && rule.Gain == 0) {
		return invalid("unit.charge", "threshold must be positive and charge must gain or trigger")
	}
	if rule.Trigger && (charge.TriggerEffect.Kind != charge.Kind || charge.TriggerEffect.CoefficientPermille <= 0) {
		return invalid("unit.charge.trigger_effect", "trigger requires a matching effect and positive coefficient")
	}
	switch charge.TargetRule {
	case pb.TargetRule_TARGET_RULE_UNSPECIFIED:
	case pb.TargetRule_TARGET_RULE_ENEMY_SINGLE:
	case pb.TargetRule_TARGET_RULE_ENEMY_ALL:
	default:
		return invalid("unit.charge.target_rule", "must target enemies")
	}
	return nil
}

// invalid 构造包含字段名和失败原因的校验错误。
func invalid(field, reason string) error { return fmt.Errorf("invalid %s: %s", field, reason) }
