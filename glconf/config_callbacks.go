package glconf

import "sync"

var registerConfigCallbacksOnce = sync.OnceFunc(registerConfigCallbacks)

// registerConfigCallbacks 在配置表初始化后、数据加载前注册内置回调。
func registerConfigCallbacks() {
	RegisterAfterLoad(ActvRewardCfgKey, onShopRewardConfigLoaded)
	RegisterAfterLoad(BattleEquipCfgKey, onShopEquipmentConfigLoaded)
	RegisterAfterLoad(ActvShopGoodsCfgKey, rebuildShopGoodsGroups)
	RegisterAfterLoad(TalentRuleCfgKey, loadTalentRule)
	RegisterAfterLoad(TalentNodeCfgKey, loadTalentNodes)
	RegisterAfterLoad(TalentBranchCfgKey, loadTalentBranches)
	RegisterAfterLoad(LoadoutInitCfgKey, loadSoulJadeInit)
	RegisterAfterLoad(SoulJadeLevelCfgKey, loadSoulJadeLevels)
	RegisterAfterLoad(SoulJadeEffectAffixCfgKey, loadSoulJadeEffects)
	RegisterAfterLoad(BuffCfgKey, rebuildBuffDependents)
	RegisterAfterLoad(EquipmentSlotCfgKey, loadEquipmentSlots)
	RegisterAfterLoad(BattleEquipCfgKey, loadBattleEquipBuffs)
	RegisterAfterLoad(BattleStatusCfgKey, loadBattleStatusAttributes)
	RegisterAfterLoad(ActvOnlineCfgKey, loadActvTiming)
	RegisterAfterLoad(BattleMonsterGroupCfgKey, loadBattleMonsterGroups)
	RegisterAfterLoad(PlayerInitRoleCfgKey, loadInitialRoleProfiles)
	RegisterAfterLoad(BattleRoleCfgKey, loadInitialBattleRoles)

	RegisterAfterLoad(ActvTaskLotteryCfgKey, rebuildTaskLotterySettings)
	RegisterAfterLoad(ActvLotteryPoolCfgKey, rebuildTaskLotterySettings)
	RegisterAfterLoad(ActvTaskCfgKey, rebuildTaskLotterySettings)
	RegisterAfterLoad(ActvLotteryRewardCfgKey, rebuildTaskLotterySettings)
	RegisterAfterLoad(ActvRewardCfgKey, rebuildTaskLotterySettings)
	RegisterAfterLoad(BattleEquipCfgKey, rebuildTaskLotterySettings)
	RegisterAfterLoad(ActvShopGoodsCfgKey, rebuildTaskLotterySettings)
}

// rebuildBuffDependents 在属性词条配置更新后重新校验引用属性词条的魂玉等级和天赋目录。
func rebuildBuffDependents(*CsvConf) {
	if levels, ok := csvSoulJadeLevelCfg.Load().(*CsvConf); ok {
		loadSoulJadeLevels(levels)
	}
	if nodes, ok := csvTalentNodeCfg.Load().(*CsvConf); ok {
		loadTalentNodes(nodes)
	}
}
