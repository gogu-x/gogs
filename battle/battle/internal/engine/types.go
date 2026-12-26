package engine

import (
	"fmt"
	buffspec "github.com/gogu-x/gogs/battle/battle/internal/buff/spec"
	"github.com/gogu-x/gogs/battle/robot/strategy"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
)

// StatusConfig 表示状态配置，持续毫秒数与持续回合数只能选择一种。
type StatusConfig struct {
	Shared        bool              // 同技能、同状态的不同施加者共用持续时间。
	phase         *PassiveAura      // 被动状态的本场数据，独立于配置表和角色存档。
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
	ConfigID int32 // 技能编号 BattleSkillCfg.skill_id，与战斗操作使用的字符串编号对应。
	CastRule string
	Triggers []SkillTrigger // 出手和事件响应都使用这份有序的触发规则。

	MonsterWindupMS   int64 // 技能定义指定的怪物预告时间，仅在支持格挡的玩法启用。
	WindupMS          int64 // 可格挡重击从锁定单个目标到命中的毫秒数，为零表示即时技能。
	ID                string
	InitialCooldownMS int64 // 从本单位入场起至首次可释放的毫秒数。
	CooldownMS        int64 // 成功释放后至再次可释放的毫秒数。
	TargetRule        pb.TargetRule
}

// SkillTrigger 将触发条件与有序效果列表分开。一个触发只判断一次，成功后执行所有步骤。
type SkillTrigger struct {
	ID        int32
	Event     EventType
	Priority  int32
	Sources   []int32
	Charge    *ChargeRule      // 有效命中积攒条件。达标效果保存在 Steps 中。
	Buff      *buffspec.Config // 积攒型自身 Buff 的编译配置（来自 BattleBuffCfg，未配置时按 ChargeRule 合成）。
	Condition TriggerRule
	Phase     PhaseCondition `json:"-"`
	Steps     []SkillStep
}

// SkillStep 是一次效果执行所需的只读参数，不持有战斗中的计数或冷却。
type SkillStep struct {
	EffectID int32         // 技能效果表编号。
	ID       int32         // 所属技能编号，写入战报。
	Handler  SkillHandler  `json:"-"` // 通用事件直出效果（1~3）处理器。
	Action   Action        `json:"-"` // 统一动作处理器（5~51：核心联动与同步阶段效果）。
	Config   *ActionConfig // 动作按参数名读取的专属参数。
	Direct   *EffectConfig // 直出效果配置（1~4）。

	ReportType       pb.EffectType // 战报效果类型。
	TargetRule       pb.TargetRule // 目标选取规则。
	Status           *StatusConfig // 附加状态配置。
	StatusTargetRule pb.TargetRule // 附加状态目标规则。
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
	Skills          SkillSet
	CarriedItems    []*pb.BattleCarriedItem
	InitialStatus   []StatusConfig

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
	BattleID     string                 `json:"battle_id"`               // 战斗唯一编号。
	BattleType   pb.BattleType          `json:"battle_type"`             // 战斗业务类型。
	Outcome      pb.BattleOutcome       `json:"outcome"`                 // 最终胜负结果。
	ElapsedMs    int64                  `json:"elapsed_ms"`              // 战斗总耗时（毫秒）。
	TotalActions uint64                 `json:"total_actions,omitempty"` // 本场累计总行动次数。
	Units        []*pb.BattleUnitResult `json:"units"`                   // 终局时全部单位状态快照。
	Events       []*pb.BattleEvent      `json:"events"`                  // 完整有序战斗事件列表。
	Checksum     string                 `json:"checksum"`                // 战报校验摘要。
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
		for _, status := range unit.InitialStatus {
			if err := status.Validate(); err != nil {
				return err
			}
		}
		if err := unit.Skills.validate(); err != nil {
			return err
		}
	}
	if !teams[pb.BattleTeam_BATTLE_TEAM_ATTACKER] || !teams[pb.BattleTeam_BATTLE_TEAM_DEFENDER] {
		return invalid("units", "both teams required")
	}
	return nil
}

// invalid 构造包含字段名和失败原因的校验错误。
func invalid(field, reason string) error { return fmt.Errorf("invalid %s: %s", field, reason) }
