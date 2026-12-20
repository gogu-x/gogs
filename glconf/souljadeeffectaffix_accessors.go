package glconf

const (
	SoulJadePoolSolo   int32 = 1 // 单人可用的通用效果。
	SoulJadePoolTeam   int32 = 2 // 依赖队友的通用效果。
	SoulJadePoolBranch int32 = 3 // 当前魂玉的可选分支。
	SoulJadePoolLegacy int32 = 4 // 保留存档的旧核心词条，不再随机发放。
)

// GetPool 返回效果词条分类，零兼容原有未分组配置。
func (cfg *SoulJadeEffectAffixCfg) GetPool() int32 {
	if cfg == nil {
		return 0
	}
	return cfg.Pool
}

// GetCfgID 返回魂玉效果词条 ID。
func (cfg *SoulJadeEffectAffixCfg) GetCfgID() int32 {
	if cfg == nil {
		return 0
	}
	return cfg.CfgID
}

// GetName 返回魂玉效果词条名称。
func (cfg *SoulJadeEffectAffixCfg) GetName() string {
	if cfg == nil {
		return ""
	}
	return cfg.Name
}

// GetPassiveID 返回引用的通用战斗被动 ID。
func (cfg *SoulJadeEffectAffixCfg) GetPassiveID() int32 {
	if cfg == nil {
		return 0
	}
	return cfg.PassiveID
}

// GetRollWeight 返回洗练抽取权重。
func (cfg *SoulJadeEffectAffixCfg) GetRollWeight() int32 {
	if cfg == nil {
		return 0
	}
	return cfg.RollWeight
}

// ValidSoulJadeEffectAffixCfg 检查魂玉洗练词条及其引用的通用被动配置是否可用。
func ValidSoulJadeEffectAffixCfg(cfg *SoulJadeEffectAffixCfg) bool {
	if cfg == nil || cfg.GetCfgID() <= 4 || cfg.GetRollWeight() <= 0 ||
		cfg.GetPool() < 0 || cfg.GetPool() > SoulJadePoolLegacy {
		return false
	}
	return GetValidBattlePassive(cfg.GetPassiveID()) != nil
}
