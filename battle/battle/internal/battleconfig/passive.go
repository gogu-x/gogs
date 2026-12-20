package battleconfig

import (
	"fmt"

	"github.com/gogu-x/gogs/battle/battle/internal/engine"
	"github.com/gogu-x/gogs/battle/battle/internal/skilleffect"
	"github.com/gogu-x/gogs/battle/battle/internal/trigger"
	"github.com/gogu-x/gogs/battle/battle/internal/trigger/charge"
	"github.com/gogu-x/gogs/battle/battle/internal/trigger/event"
	"github.com/gogu-x/gogs/glconf"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
)

// buildRolePassives 将 Game 权威提供的通用被动 ID 编译为角色的积攒效果与事件被动。
func (c *Compiler) buildRolePassives(role *pb.Role) ([]engine.ChargeEffectConfig, []engine.PassiveConfig, error) {
	ids := role.GetPassiveIds()
	charges := make([]engine.ChargeEffectConfig, 0, len(ids))
	synergies := make([]engine.PassiveConfig, 0)
	seenIDs := make(map[int32]bool, len(ids))
	seenChargeKinds := make(map[pb.EffectType]bool)
	for _, id := range ids {
		if seenIDs[id] {
			return nil, nil, fmt.Errorf("role id=%s has duplicate battle passive id=%d", role.GetRoleId(), id)
		}
		seenIDs[id] = true
		base := glconf.GetValidBattlePassive(id)
		if base == nil {
			return nil, nil, fmt.Errorf("role id=%s has invalid battle passive id=%d", role.GetRoleId(), id)
		}
		level, ok := role.GetPassiveLevels()[id]
		if !ok {
			level = 1
		}
		config, err := passiveAtLevel(base, level)
		if err != nil {
			return nil, nil, fmt.Errorf("role id=%s passive id=%d: %w", role.GetRoleId(), id, err)
		}
		switch config.GetTriggerMode() {
		case glconf.PassiveTriggerJade:
			special, err := engine.NewJadePassive(id, int64(config.GetTriggerCooldownMS()), config.GetParams())
			if err != nil {
				return nil, nil, fmt.Errorf("role id=%s: %w", role.GetRoleId(), err)
			}
			special.ExtraChancePermille = config.extraChance
			synergies = append(synergies, special)
		case glconf.PassiveTriggerCharge:
			kind := config.GetEffectType()
			if seenChargeKinds[kind] {
				return nil, nil, fmt.Errorf("role id=%s has duplicate battle passive charge effect type=%d", role.GetRoleId(), kind)
			}
			seenChargeKinds[kind] = true
			charges = append(charges, engine.ChargeEffectConfig{
				PassiveID: id,
				Kind:      kind,
				Condition: charge.Rule{
					Threshold: int64(config.GetTriggerThreshold()),
					Gain:      int64(config.GetGainPerHit()),
					Trigger:   true,
				},
				TargetRule: config.GetTargetRule(),
				TriggerEffect: engine.EffectConfig{
					Kind:                kind,
					CoefficientPermille: int64(config.GetDamageCoefficientPermille()),
				},
			})
		case glconf.PassiveTriggerModify, glconf.PassiveTriggerReact, glconf.PassiveTriggerEvent:
			rule := trigger.Rule{
				Event:               event.Passive,
				Relation:            event.Self,
				UseCoreCount:        config.GetTriggerMode() != glconf.PassiveTriggerEvent,
				SourcePassiveIDs:    append([]int32(nil), config.GetSourcePassiveIDs()...),
				EveryN:              config.GetTriggerEveryN(),
				ComboWindowMS:       int64(config.GetComboWindowMS()),
				RequireTargetDebuff: config.GetRequireTargetDebuff(),
				ChancePermille:      config.GetTriggerChancePermille(),
				CooldownMS:          int64(config.GetTriggerCooldownMS()),
			}
			var handler engine.PassiveHandler
			if config.GetTriggerMode() == glconf.PassiveTriggerEvent {
				rule.Event = event.Kind(config.GetTriggerEvent())
				rule.Relation = event.Relation(config.GetTriggerRelation())
				effect := skilleffect.EventEffect{
					UseEventAmount: config.GetHealBasis() == glconf.PassiveHealEventAmount,
					UseMaxHP:       config.GetHealBasis() == glconf.PassiveHealMaxHP,
				}
				handler.Trigger = effect.Trigger
			} else {
				var ok bool
				handler, ok = skilleffect.Passive(id)
				if !ok {
					return nil, nil, fmt.Errorf("role id=%s battle passive id=%d has no effect handler", role.GetRoleId(), id)
				}
			}
			synergy := engine.PassiveConfig{
				Handler: handler, ID: id, Condition: rule,
				EffectType:                config.GetEffectType(),
				TargetRule:                config.GetTargetRule(),
				DamageCoefficientPermille: int64(config.GetDamageCoefficientPermille()),
				BonusDamagePermille:       int64(config.GetBonusDamagePermille()),
				HealCoefficientPermille:   int64(config.GetHealCoefficientPermille()),
				StatusTargetRule:          config.GetStatusTargetRule(),
				BonusChargeGain:           int64(config.GetBonusChargeGain()),
				ExtraChancePermille:       config.extraChance,
			}
			if statusID := config.GetStatusID(); statusID > 0 {
				status, err := c.buildStatus(statusID)
				if err != nil {
					return nil, nil, fmt.Errorf("role id=%s passive id=%d: %w", role.GetRoleId(), id, err)
				}
				if err := config.growStatus(&status); err != nil {
					return nil, nil, fmt.Errorf("role id=%s passive id=%d: %w", role.GetRoleId(), id, err)
				}
				synergy.Status = &status
			}
			synergies = append(synergies, synergy)
		default:
			return nil, nil, fmt.Errorf("role id=%s has unsupported battle passive mode=%d for id=%d", role.GetRoleId(), config.GetTriggerMode(), id)
		}
	}
	for id := range role.GetPassiveLevels() {
		if !seenIDs[id] {
			return nil, nil, fmt.Errorf("role id=%s has level for missing passive id=%d", role.GetRoleId(), id)
		}
	}
	return charges, synergies, nil
}
