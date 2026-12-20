package battleconfig

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/gogu-x/gogs/battle/battle/internal/engine"
	"github.com/gogu-x/gogs/glconf"
)

// leveledPassive 只在单个角色编译期间使用，所有等级增量均落在私有副本上。
type leveledPassive struct {
	glconf.BattlePassiveCfg
	extraChance   int32
	extraDuration int64
}

// passiveAtLevel 仅增长本玉声明的字段，目标数、次数和触发条件均保留原值。
func passiveAtLevel(base *glconf.BattlePassiveCfg, level int32) (leveledPassive, error) {
	cfg := leveledPassive{BattlePassiveCfg: *base}
	if level < 1 || level > 20 {
		return cfg, fmt.Errorf("invalid passive level %d", level)
	}
	if level == 1 {
		return cfg, nil
	}
	delta := int64(level-1) * int64(base.GrowthStep)
	if base.GrowthField == "cooldown" {
		cooldown := int64(base.GetTriggerCooldownMS()) + delta
		if delta >= 0 || cooldown < 0 {
			return cfg, fmt.Errorf("invalid passive cooldown growth %d", delta)
		}
		cfg.TriggerCooldownMS = int32(cooldown)
		return cfg, nil
	}
	if delta <= 0 {
		return cfg, fmt.Errorf("invalid passive growth %d", delta)
	}
	var field *int32
	switch base.GrowthField {
	case "damage":
		field = &cfg.DamageCoefficientPermille
	case "bonus":
		field = &cfg.BonusDamagePermille
	case "heal":
		field = &cfg.HealCoefficientPermille
	case "duration":
		if base.GetStatusID() <= 0 {
			return cfg, fmt.Errorf("duration growth requires a status")
		}
		cfg.extraDuration = delta
		return cfg, nil
	case "extra":
		if delta > 1000 || (base.GetCfgID() != 1011 && base.GetCfgID() != 1202 && base.GetCfgID() != 1219) {
			return cfg, fmt.Errorf("invalid passive extra chance %d", delta)
		}
		cfg.extraChance = int32(delta)
		return cfg, nil
	default:
		raw, ok := strings.CutPrefix(base.GrowthField, "param")
		index, err := strconv.Atoi(raw)
		if !ok || err != nil || index < 0 || index >= len(base.GetParams()) || base.GetTriggerMode() != glconf.PassiveTriggerJade {
			return cfg, fmt.Errorf("invalid passive growth field %q", base.GrowthField)
		}
		cfg.Params = slices.Clone(base.GetParams())
		field = &cfg.Params[index]
	}
	value := int64(*field) + delta
	if *field <= 0 || value > math.MaxInt32 {
		return cfg, fmt.Errorf("invalid passive growth for %s: %d", base.GrowthField, value)
	}
	*field = int32(value)
	return cfg, nil
}

// growStatus 只延长本次编译所得状态的毫秒时长，不影响其他角色复用同一状态的技能。
func (cfg leveledPassive) growStatus(status *engine.StatusConfig) error {
	if cfg.extraDuration == 0 {
		return nil
	}
	if status.DurationMS <= 0 || status.DurationMS > math.MaxInt64-cfg.extraDuration {
		return fmt.Errorf("invalid passive status duration %d", status.DurationMS)
	}
	status.DurationMS += cfg.extraDuration
	return nil
}
