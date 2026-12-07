package cultivation

import (
	"github.com/gogu-x/gogs/game/play/internal/player/asset"
	"github.com/gogu-x/gogs/game/play/internal/player/role"
)

// Player 提供修炼模块需要的玩家内存数据。
type Player interface {
	GetUID() uint64
	GetRoleMgr() *role.Mgr
	GetCultivationMgr() *Mgr
	SetCultivationMgr(*Mgr)
	GetAssetMgr() *asset.Mgr
	MarkDirty()
}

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
