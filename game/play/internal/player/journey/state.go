package journey

// State 保存角色修炼、每日任务和成就数据。
// +deepcopy-gen=true
//
//go:generate accessor-gen
type State struct {
	RealmID     int32            `bson:"realm_id"`     // 当前境界。
	Progress    float64          `bson:"progress"`     // 已结算修为。
	Updated     int64            `bson:"updated"`      // 上次结算时间戳（毫秒）。
	NextAction  int64            `bson:"next_action"`  // 下次可操作时间戳。
	Version     uint64           `bson:"version"`      // 操作版本。
	Day         string           `bson:"day"`          // 区服自然日。
	Pills       map[int32]int32  `bson:"pills"`        // 每种丹药库存。
	Daily       map[string]int32 `bson:"daily"`        // 本日累计指标。
	Lifetime    map[string]int32 `bson:"lifetime"`     // 累计指标。
	DailyClaims map[int32]bool   `bson:"daily_claims"` // 本日已领取任务。
	Claims      map[int32]bool   `bson:"claims"`       // 已领取成就。
}
