package cultivation

// Mgr 保存角色境界和修为。
// +deepcopy-gen=true
//
//go:generate accessor-gen
type Mgr struct {
	RealmID  int32   `bson:"realm_id"` // 当前境界，对应 CultivationRealmCfg.id。
	Progress float64 `bson:"progress"` // 当前境界已结算修为。
	Updated  int64   `bson:"updated"`  // 上次结算修为的时间戳（毫秒）。
}

// New 创建处于初始境界的修炼数据，结算起点为 stamp。
func New(realmID int32, stamp int64) *Mgr {
	return &Mgr{RealmID: realmID, Updated: stamp}
}

// ApplySettlement 一起写入结算后的修为和时间。
func (m *Mgr) ApplySettlement(progress float64, stamp int64) {
	m.SetProgress(progress)
	m.SetUpdated(stamp)
}

// AdvanceRealm 更新境界并重置该境界的修为。
func (m *Mgr) AdvanceRealm(next int32) {
	m.SetRealmID(next)
	m.SetProgress(0)
}
