package glconf

import (
	"sync/atomic"

	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
)

const (
	// PassiveTriggerCharge 表示命中积攒满后触发的核心被动模式。
	PassiveTriggerCharge int32 = 1
	// PassiveTriggerModify 表示在关联核心被动结算时叠加状态或增伤的修饰模式。
	PassiveTriggerModify int32 = 2
	// PassiveTriggerReact 表示监听关联核心被动触发后执行追击、增益、互充或共鸣的联动模式。
	PassiveTriggerReact int32 = 3
	// PassiveTriggerEvent 表示按战斗事件和单位关系触发的被动模式。
	PassiveTriggerEvent int32 = 4
	// PassiveTriggerJade 表示按被动编号绑定魂玉的独立战斗机制。
	PassiveTriggerJade int32 = 5
)

// 战斗事件编号与 BattlePassiveCfg.TriggerEvent 保持一致。
const (
	PassiveEventAttack        int32 = 1 // 每次攻击行动有效命中后一次。
	PassiveEventDamaged       int32 = 2 // 目标实际受伤。
	PassiveEventCritical      int32 = 3 // 来源造成暴击。
	PassiveEventHeal          int32 = 4 // 目标实际回血。
	PassiveEventDeath         int32 = 5 // 目标死亡。
	PassiveEventStatusApplied int32 = 6 // 目标获得或刷新状态。
	PassiveEventPassive       int32 = 7 // 来源完成核心被动。
)

// 攻击、暴击和核心被动按来源判断关系，其他事件按目标判断。
const (
	PassiveRelationSelf  int32 = 1 // 自身。
	PassiveRelationAlly  int32 = 2 // 除自身以外的友方。
	PassiveRelationEnemy int32 = 3 // 敌方。
)

// 事件触发治疗时，按指定基数计算治疗量。
const (
	PassiveHealAttack      int32 = 0 // 自身攻击力。
	PassiveHealEventAmount int32 = 1 // 本次实际伤害或回血量。
	PassiveHealMaxHP       int32 = 2 // 自身最大生命值。
)

var battlePassiveCatalog atomic.Pointer[map[int32]*BattlePassiveCfg]

// GetCfgID 返回战斗通用被动 ID。
func (cfg *BattlePassiveCfg) GetCfgID() int32 {
	if cfg == nil {
		return 0
	}
	return cfg.CfgID
}

// GetName 返回被动名称。
func (cfg *BattlePassiveCfg) GetName() string {
	if cfg == nil {
		return ""
	}
	return cfg.Name
}

// GetEffectType 返回战斗效果协议类型。
func (cfg *BattlePassiveCfg) GetEffectType() pb.EffectType {
	if cfg == nil {
		return pb.EffectType_EFFECT_TYPE_UNSPECIFIED
	}
	return pb.EffectType(cfg.EffectType)
}

// GetTriggerMode 返回被动触发模式。
func (cfg *BattlePassiveCfg) GetTriggerMode() int32 {
	if cfg == nil {
		return 0
	}
	return cfg.TriggerMode
}

// GetSourcePassiveIDs 返回关联核心被动 ID 列表。
func (cfg *BattlePassiveCfg) GetSourcePassiveIDs() []int32 {
	if cfg == nil {
		return nil
	}
	return cfg.SourcePassiveIDs
}

// GetTriggerThreshold 返回触发所需积攒值。
func (cfg *BattlePassiveCfg) GetTriggerThreshold() int32 {
	if cfg == nil {
		return 0
	}
	return cfg.TriggerThreshold
}

// GetGainPerHit 返回每次有效命中增加的积攒值。
func (cfg *BattlePassiveCfg) GetGainPerHit() int32 {
	if cfg == nil {
		return 0
	}
	return cfg.GainPerHit
}

// GetDamageCoefficientPermille 返回触发伤害系数。
func (cfg *BattlePassiveCfg) GetDamageCoefficientPermille() int32 {
	if cfg == nil {
		return 0
	}
	return cfg.DamageCoefficientPermille
}

// GetTargetRule 返回效果目标规则。
func (cfg *BattlePassiveCfg) GetTargetRule() pb.TargetRule {
	if cfg == nil {
		return pb.TargetRule_TARGET_RULE_UNSPECIFIED
	}
	return pb.TargetRule(cfg.TargetRule)
}

// GetStatusID 返回附加状态配置 ID。
func (cfg *BattlePassiveCfg) GetStatusID() int32 {
	if cfg == nil {
		return 0
	}
	return cfg.StatusID
}

// GetStatusTargetRule 返回附加状态目标规则。
func (cfg *BattlePassiveCfg) GetStatusTargetRule() pb.TargetRule {
	if cfg == nil {
		return pb.TargetRule_TARGET_RULE_UNSPECIFIED
	}
	return pb.TargetRule(cfg.StatusTargetRule)
}

// GetBonusDamagePermille 返回强化追加伤害系数。
func (cfg *BattlePassiveCfg) GetBonusDamagePermille() int32 {
	if cfg == nil {
		return 0
	}
	return cfg.BonusDamagePermille
}

// GetHealCoefficientPermille 返回触发治疗系数。
func (cfg *BattlePassiveCfg) GetHealCoefficientPermille() int32 {
	if cfg == nil {
		return 0
	}
	return cfg.HealCoefficientPermille
}

// GetBonusChargeGain 返回联动增加的积攒值。
func (cfg *BattlePassiveCfg) GetBonusChargeGain() int32 {
	if cfg == nil {
		return 0
	}
	return cfg.BonusChargeGain
}

// GetTriggerEveryN 返回按核心触发或事件次数计算的生效周期。
func (cfg *BattlePassiveCfg) GetTriggerEveryN() int32 {
	if cfg == nil {
		return 0
	}
	return cfg.TriggerEveryN
}

// GetComboWindowMS 返回双核共鸣时间窗口毫秒数。
func (cfg *BattlePassiveCfg) GetComboWindowMS() int32 {
	if cfg == nil {
		return 0
	}
	return cfg.ComboWindowMS
}

// GetRequireTargetDebuff 返回是否要求目标存在减速或控制状态。
func (cfg *BattlePassiveCfg) GetRequireTargetDebuff() bool {
	if cfg == nil {
		return false
	}
	return cfg.RequireTargetDebuff != 0
}

// GetTriggerEvent 返回被动监听的战斗事件编号。
func (cfg *BattlePassiveCfg) GetTriggerEvent() int32 {
	if cfg == nil {
		return 0
	}
	return cfg.TriggerEvent
}

// GetTriggerRelation 返回事件主体与被动持有者的关系。
func (cfg *BattlePassiveCfg) GetTriggerRelation() int32 {
	if cfg == nil {
		return 0
	}
	return cfg.TriggerRelation
}

// GetTriggerChancePermille 返回触发概率的千分值，零表示必定触发。
func (cfg *BattlePassiveCfg) GetTriggerChancePermille() int32 {
	if cfg == nil {
		return 0
	}
	return cfg.TriggerChancePermille
}

// GetTriggerCooldownMS 返回触发冷却毫秒数，零表示无冷却。
func (cfg *BattlePassiveCfg) GetTriggerCooldownMS() int32 {
	if cfg == nil {
		return 0
	}
	return cfg.TriggerCooldownMS
}

// GetHealBasis 返回事件治疗所用的基数类型。
func (cfg *BattlePassiveCfg) GetHealBasis() int32 {
	if cfg == nil {
		return 0
	}
	return cfg.HealBasis
}

// GetParams 返回魂玉专属机制的只读参数，顺序见战斗被动表。
func (cfg *BattlePassiveCfg) GetParams() []int32 {
	if cfg == nil {
		return nil
	}
	return cfg.Params
}

// validJadePassive 只接受已实现的专属、分支和联动，参数数量由 Battle 的处理器校验。
func validJadePassive(cfg *BattlePassiveCfg) bool {
	id := cfg.GetCfgID()
	if cfg.TriggerCooldownMS < 0 || cfg.TriggerEvent != 0 || cfg.TriggerRelation != 0 ||
		cfg.TriggerChancePermille != 0 || cfg.HealBasis != 0 {
		return false
	}
	for _, n := range cfg.GetParams() {
		if n <= 0 {
			return false
		}
	}
	return (id >= 1101 && id <= 1106) || id == 1108 || (id >= 1110 && id <= 1120) ||
		(id >= 1201 && id <= 1212) || id == 1215 || id == 1216 ||
		(id >= 1219 && id <= 1240) || (id >= 2101 && id <= 2114)
}

// ValidBattlePassiveCfg 校验通用战斗被动配置是否可用。
func ValidBattlePassiveCfg(cfg *BattlePassiveCfg) bool {
	if cfg == nil || cfg.GetCfgID() <= 0 {
		return false
	}
	if cfg.TriggerMode == PassiveTriggerJade {
		return validJadePassive(cfg)
	}
	if cfg.TriggerMode == PassiveTriggerEvent {
		return validPassiveEvent(cfg)
	}
	if cfg.TriggerEvent != 0 || cfg.TriggerRelation != 0 || cfg.TriggerChancePermille != 0 || cfg.TriggerCooldownMS != 0 || cfg.HealBasis != 0 {
		return false
	}
	switch cfg.GetTriggerMode() {
	case PassiveTriggerCharge:
		if cfg.GetTriggerThreshold() <= 0 || cfg.GetGainPerHit() <= 0 || cfg.GetDamageCoefficientPermille() <= 0 {
			return false
		}
		if cfg.GetEffectType() != pb.EffectType_EFFECT_TYPE_ICE_BURST && cfg.GetEffectType() != pb.EffectType_EFFECT_TYPE_THUNDER {
			return false
		}
		return cfg.GetTargetRule() == pb.TargetRule_TARGET_RULE_ENEMY_ALL || cfg.GetTargetRule() == pb.TargetRule_TARGET_RULE_ENEMY_SINGLE
	case PassiveTriggerModify:
		if len(cfg.GetSourcePassiveIDs()) == 0 || cfg.GetTriggerEveryN() <= 0 {
			return false
		}
		return cfg.GetStatusID() > 0 || cfg.GetBonusDamagePermille() > 0
	case PassiveTriggerReact:
		if len(cfg.GetSourcePassiveIDs()) == 0 || cfg.GetTriggerEveryN() <= 0 {
			return false
		}
		return cfg.GetDamageCoefficientPermille() > 0 || cfg.GetHealCoefficientPermille() > 0 || cfg.GetStatusID() > 0 || cfg.GetBonusChargeGain() > 0
	default:
		return false
	}
}

// validPassiveEvent 校验事件条件，排除仅适用于积攒、强化或联动的参数。
func validPassiveEvent(cfg *BattlePassiveCfg) bool {
	if cfg.TriggerEvent < PassiveEventAttack || cfg.TriggerEvent > PassiveEventPassive ||
		cfg.TriggerRelation < PassiveRelationSelf || cfg.TriggerRelation > PassiveRelationEnemy ||
		cfg.TriggerChancePermille < 0 || cfg.TriggerChancePermille > 1000 ||
		cfg.TriggerCooldownMS < 0 || cfg.TriggerEveryN < 0 {
		return false
	}
	if cfg.TriggerThreshold != 0 || cfg.GainPerHit != 0 || cfg.BonusDamagePermille != 0 ||
		cfg.BonusChargeGain != 0 || cfg.ComboWindowMS != 0 || cfg.RequireTargetDebuff != 0 {
		return false
	}
	for _, id := range cfg.SourcePassiveIDs {
		if cfg.TriggerEvent != PassiveEventPassive || id <= 0 {
			return false
		}
	}
	return validPassiveEventEffect(cfg)
}

// validPassiveEventEffect 校验伤害、治疗和附加状态，允许伤害或治疗同时附加状态。
func validPassiveEventEffect(cfg *BattlePassiveCfg) bool {
	damage, heal := cfg.DamageCoefficientPermille, cfg.HealCoefficientPermille
	if damage < 0 || heal < 0 || cfg.StatusID < 0 || (damage > 0 && heal > 0) {
		return false
	}
	if !validPassiveTarget(cfg.GetTargetRule(), damage > 0 || heal > 0) ||
		!validPassiveTarget(cfg.GetStatusTargetRule(), cfg.StatusID > 0) {
		return false
	}
	if cfg.HealBasis < PassiveHealAttack || cfg.HealBasis > PassiveHealMaxHP || (heal == 0 && cfg.HealBasis != 0) {
		return false
	}
	if cfg.HealBasis == PassiveHealEventAmount {
		switch cfg.TriggerEvent {
		case PassiveEventDamaged, PassiveEventCritical, PassiveEventHeal, PassiveEventDeath:
		default:
			return false
		}
	}
	var kind pb.EffectType
	switch {
	case damage > 0:
		kind = pb.EffectType_EFFECT_TYPE_DAMAGE
	case heal > 0:
		kind = pb.EffectType_EFFECT_TYPE_HEAL
	case cfg.StatusID > 0:
		kind = pb.EffectType_EFFECT_TYPE_APPLY_STATUS
	default:
		return false
	}
	return cfg.GetEffectType() == pb.EffectType_EFFECT_TYPE_UNSPECIFIED || cfg.GetEffectType() == kind
}

// validPassiveTarget 检查已配置效果的选敌规则，未配置效果时对应规则必须留空。
func validPassiveTarget(rule pb.TargetRule, required bool) bool {
	if !required {
		return rule == pb.TargetRule_TARGET_RULE_UNSPECIFIED
	}
	switch rule {
	case pb.TargetRule_TARGET_RULE_ENEMY_SINGLE, pb.TargetRule_TARGET_RULE_ENEMY_ALL,
		pb.TargetRule_TARGET_RULE_ALLY_LOWEST_HP, pb.TargetRule_TARGET_RULE_SELF:
		return true
	default:
		return false
	}
}

// loadBattlePassives 在 BattlePassiveCfg 加载后构建有效被动目录，并刷新依赖它的魂玉词条目录。
func loadBattlePassives(table *CsvConf) {
	valid := make(map[int32]*BattlePassiveCfg, table.NumRecord())
	for index := range table.NumRecord() {
		passive := table.Record(index).(*BattlePassiveCfg)
		if ValidBattlePassiveCfg(passive) {
			valid[passive.GetCfgID()] = passive
		}
	}
	battlePassiveCatalog.Store(&valid)
	if effects, ok := csvSoulJadeEffectAffixCfg.Load().(*CsvConf); ok {
		loadSoulJadeEffects(effects)
	}
}

// GetValidBattlePassive 返回通过校验的通用战斗被动配置。
func GetValidBattlePassive(id int32) *BattlePassiveCfg {
	if catalog := battlePassiveCatalog.Load(); catalog != nil {
		return (*catalog)[id]
	}
	return nil
}
