package glconf

// GetValidPlayerInitRole 按主键读取初始角色配置，校验初始等级和战斗角色引用。
func GetValidPlayerInitRole(id int32) *PlayerInitRoleCfg {
	profiles, _ := csvPlayerInitRoleCfg.Load().(*CsvConf)
	row, _ := profiles.Get(id).(*PlayerInitRoleCfg)
	if row == nil || row.GetLevel() <= 0 || row.GetRoleConfigID() <= 0 {
		return nil
	}
	roles, _ := csvBattleRoleCfg.Load().(*CsvConf)
	if roles.Get(row.GetRoleConfigID()) == nil {
		return nil
	}
	return row
}
