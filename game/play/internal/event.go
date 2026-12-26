package internal

import (
	"github.com/gogu-x/gogs/game/play/internal/core"
	"github.com/gogu-x/gogs/game/play/internal/ctl/ctl_battle"
	"github.com/gogu-x/gogs/game/play/internal/ctl/ctl_guild"
	"github.com/gogu-x/gogs/game/play/internal/ctl/ctl_ladder"
	"github.com/gogu-x/gogs/game/play/internal/ctl/ctl_task"
	"github.com/gogu-x/gogs/game/play/internal/ctl/ctl_tower"
)

// InitEvent 注册当前玩家角色的业务事件监听器，各模块在自己的 RegisterEvent 中注册。
func InitEvent(actor *core.PlayerActor) {
	ctl_guild.RegisterEvent(actor)
	ctl_tower.RegisterEvent(actor)
	ctl_task.RegisterEvent(actor)
	ctl_battle.RegisterEvent(actor)
	ctl_ladder.RegisterEvent(actor)
}
