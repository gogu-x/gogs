package glconf

// installRecordsForTest 用内存记录替换单张配置表，供不连接 MongoDB 的单元测试使用。
func installRecordsForTest(prototype interface{}, records []interface{}, store func(*CsvConf)) error {
	table, err := newConfigForTest(prototype, records)
	if err != nil {
		return err
	}
	InitGameCfg()
	registerConfigCallbacksOnce()
	store(table)
	runAfterLoadCallbacks(table.configTypeName(), table)
	return nil
}

// newConfigForTest 按正式表的字段和主键规则构造内存配置。
func newConfigForTest(prototype interface{}, records []interface{}) (*CsvConf, error) {
	table, err := newCsv(prototype)
	if err != nil {
		return nil, err
	}
	if err := table.replaceRecords("test", records); err != nil {
		return nil, err
	}
	return table, nil
}

// configTypeName 取得测试表对应的配置类型名，用于触发加载回调。
func (table *CsvConf) configTypeName() string { return table.typeRecord.Name() }

// interfacesOf 保留记录顺序，将强类型指针列表交给通用配置加载器。
func interfacesOf[T any](values []*T) []interface{} {
	records := make([]interface{}, 0, len(values))
	for _, value := range values {
		records = append(records, value)
	}
	return records
}

// SetBattleSkillCfgForTest 安装技能主表，供入口与战斗编译的离线测试使用。
func SetBattleSkillCfgForTest(records []*BattleSkillCfg) error {
	return installRecordsForTest(&BattleSkillCfg{}, interfacesOf(records), func(table *CsvConf) { csvBattleSkillCfg.Store(table) })
}

// SetBattleSkillRulesForTest 安装触发、条件和效果明细表，并按当前技能主表重建引用索引。
func SetBattleSkillRulesForTest(triggers []*BattleSkillTriggerCfg, conditions []*BattleSkillConditionCfg, effects []*BattleSkillEffectCfg) error {
	if err := installRecordsForTest(&BattleSkillTriggerCfg{}, interfacesOf(triggers), func(t *CsvConf) { csvBattleSkillTriggerCfg.Store(t) }); err != nil {
		return err
	}
	if err := installRecordsForTest(&BattleSkillConditionCfg{}, interfacesOf(conditions), func(t *CsvConf) { csvBattleSkillConditionCfg.Store(t) }); err != nil {
		return err
	}
	return installRecordsForTest(&BattleSkillEffectCfg{}, interfacesOf(effects), func(t *CsvConf) { csvBattleSkillEffectCfg.Store(t) })
}

// SetBattleConfigsForTest 安装战斗工厂测试所需的核心配置。
func SetBattleConfigsForTest(
	roles []*BattleRoleCfg,
	skills []*BattleSkillCfg,
	equips []*BattleEquipCfg,
	monsters []*BattleMonsterCfg,
	groups []*BattleMonsterGroupCfg,
	rules []*BattleRuleCfg,
) error {
	installers := []func() error{
		func() error {
			return installRecordsForTest(&BattleRoleCfg{}, interfacesOf(roles), func(table *CsvConf) { csvBattleRoleCfg.Store(table) })
		},
		func() error {
			return installRecordsForTest(&BattleSkillCfg{}, interfacesOf(skills), func(table *CsvConf) { csvBattleSkillCfg.Store(table) })
		},
		func() error {
			return installRecordsForTest(&BattleEquipCfg{}, interfacesOf(equips), func(table *CsvConf) { csvBattleEquipCfg.Store(table) })
		},
		func() error {
			return installRecordsForTest(&BattleMonsterCfg{}, interfacesOf(monsters), func(table *CsvConf) { csvBattleMonsterCfg.Store(table) })
		},
		func() error {
			return installRecordsForTest(&BattleMonsterGroupCfg{}, interfacesOf(groups), func(table *CsvConf) { csvBattleMonsterGroupCfg.Store(table) })
		},
		func() error {
			return installRecordsForTest(&BattleRuleCfg{}, interfacesOf(rules), func(table *CsvConf) { csvBattleRuleCfg.Store(table) })
		},
	}
	for _, install := range installers {
		if err := install(); err != nil {
			return err
		}
	}
	return nil
}

// SetLadderConfigsForTest 安装天梯赛四张配置表，供不连接 MongoDB 的单元测试使用。
func SetLadderConfigsForTest(
	rules []*LadderRuleCfg,
	tiers []*LadderTierCfg,
	brackets []*LadderBracketCfg,
	rankRewards []*LadderRankRewardCfg,
) error {
	installers := []func() error{
		func() error {
			return installRecordsForTest(&LadderRuleCfg{}, interfacesOf(rules), func(table *CsvConf) { csvLadderRuleCfg.Store(table) })
		},
		func() error {
			return installRecordsForTest(&LadderTierCfg{}, interfacesOf(tiers), func(table *CsvConf) { csvLadderTierCfg.Store(table) })
		},
		func() error {
			return installRecordsForTest(&LadderBracketCfg{}, interfacesOf(brackets), func(table *CsvConf) { csvLadderBracketCfg.Store(table) })
		},
		func() error {
			return installRecordsForTest(&LadderRankRewardCfg{}, interfacesOf(rankRewards), func(table *CsvConf) { csvLadderRankRewardCfg.Store(table) })
		},
	}
	for _, install := range installers {
		if err := install(); err != nil {
			return err
		}
	}
	return nil
}

// SetBattleStatusConfigsForTest 安装状态配置。
func SetBattleStatusConfigsForTest(statuses []*BattleStatusCfg) error {
	return installRecordsForTest(&BattleStatusCfg{}, interfacesOf(statuses), func(table *CsvConf) {
		csvBattleStatusCfg.Store(table)
	})
}

// SetBattleBuffCfgForTest 安装效果 Buff 配置。
func SetBattleBuffCfgForTest(buffs []*BattleBuffCfg) error {
	return installRecordsForTest(&BattleBuffCfg{}, interfacesOf(buffs), func(table *CsvConf) {
		csvBattleBuffCfg.Store(table)
	})
}
