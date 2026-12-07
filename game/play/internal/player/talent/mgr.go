package talent

import (
	"github.com/gogu-x/gogs/game/play/internal/player/attr"
	"github.com/gogu-x/gogs/game/play/internal/player/role"
)

// Player 提供天赋模块需要的玩家内存数据。
type Player interface {
	GetUID() uint64
	GetRoleMgr() *role.Mgr
	GetTalentMgr() *Mgr
	GetAttrMgr() *attr.Mgr
	MarkDirty()
}

// Mgr persists learned nodes; clients cannot supply a point balance.
// +deepcopy-gen=true
//
//go:generate accessor-gen
type Mgr struct {
	Learned map[int32]bool `bson:"learned"` // Learned definition identifiers.
}

// New grants only the root nodes declared by the loaded catalog.
func New() *Mgr {
	if !CatalogReady() {
		return nil
	}
	return &Mgr{Learned: rootNodes()}
}
