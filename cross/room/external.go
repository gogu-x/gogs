package room

import (
	"time"

	"github.com/gogu-x/gogs/cross/kit"
	"github.com/gogu-x/gogs/cross/room/internal"
	"github.com/gogu-x/gogs/cross/room/internal/actor"
	"github.com/gogu-x/gogs/cross/room/internal/contract"
)

type Member = contract.Member
type Host = contract.Host
type Gameplay = contract.Gameplay
type SpawnSpec = internal.SpawnSpec
type Registry = internal.Registry
type ActorStopped = actor.ActorStopped
type SnapshotChanged = actor.SnapshotChanged

// NewRegistry 创建供具体跨服玩法管理器内嵌使用的底层房间实例注册表。
func NewRegistry(playKey string, serverID, nodeID int, notifier kit.Notifier, idleTimeout time.Duration) *Registry {
	return internal.NewRegistry(playKey, serverID, nodeID, notifier, idleTimeout)
}
