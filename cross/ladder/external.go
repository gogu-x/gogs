package ladder

import (
	"github.com/gogu-x/gogs/cross/kit"
	"github.com/gogu-x/gogs/cross/ladder/internal"
	"github.com/gogu-x/tree"
)

type Options = internal.Options
type BattleLauncher = internal.BattleLauncher
type BattleNode = internal.BattleNode

// New 创建跨服天梯赛玩法管理 Actor，支持通过 singleServerOnly 控制是否仅限同服匹配与打榜。
func New(serverID, nodeID int, singleServerOnly bool, notifier kit.Notifier) tree.Actor {
	return internal.NewManager(Options{
		ServerID:         serverID,
		NodeID:           nodeID,
		SingleServerOnly: singleServerOnly,
		Notifier:         notifier,
	})
}

// NewWithOptions 按指定选项（如单服开关、自定义时钟、测试用 BattleLauncher）创建天梯赛管理 Actor。
func NewWithOptions(opts Options) tree.Actor {
	return internal.NewManager(opts)
}
