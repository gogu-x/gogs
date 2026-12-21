package engine

import (
	"fmt"
	"github.com/gogu-x/gogs/battle/battle/internal/skill"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
)

// SkillSet 只存一份技能序列。普攻占首位，其他指令技能紧随其后，剩余技能由战斗事件唤起。
type SkillSet struct {
	all        []SkillConfig
	commandEnd int
}

// NewSkillSet 为每个单位创建独立的技能列表，规则和效果沿用编译后的只读数据。
func NewSkillSet(basic SkillConfig, active, triggered []SkillConfig) SkillSet {
	all := make([]SkillConfig, 1, 1+len(active)+len(triggered))
	all[0] = basic
	all = append(all, active...)
	return SkillSet{all: append(all, triggered...), commandEnd: 1 + len(active)}
}

// Basic 返回普攻配置，未装配时返回 nil。
func (s SkillSet) Basic() *SkillConfig {
	if s.commandEnd == 0 {
		return nil
	}
	return &s.all[0]
}

// Active 返回可主动释放的技能，限制切片容量以免追加时覆盖后续事件技能。
func (s SkillSet) Active() []SkillConfig {
	if s.commandEnd == 0 {
		return nil
	}
	return s.all[1:s.commandEnd:s.commandEnd]
}

// Triggered 返回按携带顺序排列的事件技能。
func (s SkillSet) Triggered() []SkillConfig { return s.all[s.commandEnd:] }

// WithActive 重新装配指令技能，保留普攻和原有的事件订阅。
func (s SkillSet) WithActive(active []SkillConfig) SkillSet {
	return NewSkillSet(*s.Basic(), active, s.Triggered())
}

// WithTriggered 重新装配事件技能，保留当前指令技能。
func (s SkillSet) WithTriggered(triggered []SkillConfig) SkillSet {
	return NewSkillSet(*s.Basic(), s.Active(), triggered)
}

// validate 确认每个指令和事件规则都能绑定到对应的执行入口。
func (set SkillSet) validate() error {
	if set.Basic() == nil || set.Basic().ID == "" {
		return invalid("unit.basic_skill", "required")
	}
	commands := set.all[:set.commandEnd]
	for i, cmd := range commands {
		steps := cmd.CommandSteps()
		if len(steps) == 0 || cmd.ID == "" {
			return invalid("unit.command", "command requires an id and at least one effect")
		}
		if (cmd.Triggers[0].Event == skill.EventBasicCommand) != (i == 0) {
			return invalid("unit.command", "skill event does not match command slot")
		}
		if cmd.InitialCooldownMS < 0 || cmd.CooldownMS < 0 {
			return invalid("unit.cooldown", "cannot be negative")
		}
		for _, step := range steps {
			if step.Direct == nil {
				return invalid("unit.effect", "command missing direct effect")
			}
			if status := step.Direct.Status; status != nil {
				if err := status.Validate(); err != nil {
					return err
				}
			}
		}
	}
	buffIDs := make(map[int32]bool)
	kindOnly := make(map[pb.EffectType]bool)
	for _, skill := range set.Triggered() {
		if len(skill.Triggers) == 0 || skill.CooldownMS < 0 {
			return invalid("unit.trigger", "missing rule or negative cooldown")
		}
		for _, rule := range skill.Triggers {
			if len(rule.Steps) == 0 {
				return invalid("unit.steps", "missing effect")
			}
			if rule.Charge != nil {
				if len(rule.Steps) != 1 || (rule.Steps[0].Direct == nil && rule.Steps[0].Action == nil) {
					return invalid("unit.charge", "missing charge effect")
				}
				step := rule.Steps[0]
				if err := validateChargeEffect(rule.Charge, step); err != nil {
					return err
				}
				if step.ID > 0 {
					if buffIDs[step.ID] {
						return invalid("unit.charge.id", "duplicate charge buff id")
					}
					buffIDs[step.ID] = true
				} else if step.Direct != nil {
					if kindOnly[step.Direct.Kind] {
						return invalid("unit.charge.kind", "duplicate kind")
					}
					kindOnly[step.Direct.Kind] = true
				}
				continue
			}
			for _, step := range rule.Steps {
				switch {
				case rule.Condition == nil || rule.Condition.EventKind() == 0:
					if rule.Phase.Match == nil || step.Action == nil {
						return invalid("unit.phase", fmt.Sprintf("missing rule or action for id=%d", step.ID))
					}
				default:
					if !rule.Condition.Valid() || step.Handler == nil && step.Action == nil {
						return invalid("unit.event", fmt.Sprintf("invalid condition or effect for id=%d", step.ID))
					}
				}
			}
		}
	}

	return nil
}

// validateChargeEffect 校验积攒型效果 Buff 的阈值、增量及触发步骤。
func validateChargeEffect(rule *ChargeRule, step SkillStep) error {
	if rule.Threshold <= 0 || rule.Gain <= 0 {
		return invalid("unit.charge", "threshold and gain must be positive")
	}
	if step.Direct != nil {
		if _, ok := DefaultEffectResolver()[step.Direct.Kind]; !ok {
			return invalid("unit.charge.kind", "unregistered charge effect kind")
		}
		if step.Direct.Kind != pb.EffectType_EFFECT_TYPE_APPLY_STATUS && step.Direct.CoefficientPermille <= 0 && step.Direct.Flat <= 0 {
			return invalid("unit.charge.trigger_effect", "trigger requires positive coefficient or flat value")
		}
	}
	return nil
}
