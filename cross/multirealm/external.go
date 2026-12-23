package multirealm

import (
	"github.com/gogu-x/gogs/cross/kit"
	"github.com/gogu-x/gogs/cross/multirealm/internal"
	"github.com/gogu-x/tree"
)

type Options = internal.Options

// New 创建跨服多人秘境玩法管理 Actor（单人与组队模式统一由该模块承载）。
func New(serverID, nodeID int, notifier kit.Notifier) tree.Actor {
	return internal.NewManager(Options{
		ServerID: serverID,
		NodeID:   nodeID,
		Notifier: notifier,
	})
}

// NewWithOptions 按指定选项（如自定义空闲时长或单服组队限制）创建多人秘境玩法管理 Actor。
func NewWithOptions(opts Options) tree.Actor {
	return internal.NewManager(opts)
}
