package battle

import (
	"github.com/gogu-x/gogs/battle/battle/internal"
	"github.com/gogu-x/gogs/battle/battle/internal/engine"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
	"github.com/gogu-x/tree"
)

type Params = internal.Params
type Mode = internal.Mode
type Source = internal.Source
type Notifier = internal.Notifier
type NotifyFunc = internal.NotifyFunc
type Repository = internal.Repository
type ActorStopped = internal.ActorStopped
type RoleAttributes = engine.RoleAttributes

// New 创建并返回一个独立运行的战斗 Actor。
func New(p Params) tree.Actor { return internal.NewBattleActor(p) }

// NewMemoryRepository 创建用于本地运行或测试的内存战报仓储。
func NewMemoryRepository() Repository { return internal.NewMemoryRepository() }

// CalculateRoleAttributes 按当前战斗配置表计算角色快照的最终战斗属性。
func CalculateRoleAttributes(role *pb.Role) (RoleAttributes, error) {
	return engine.CalculateRoleAttributes(role)
}
