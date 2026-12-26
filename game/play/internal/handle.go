package internal

import (
	"github.com/gogu-x/gogs/game/play/internal/core"
	"github.com/gogu-x/gogs/game/play/internal/ctl/ctl_actv"
	"github.com/gogu-x/gogs/game/play/internal/ctl/ctl_assets"
	"github.com/gogu-x/gogs/game/play/internal/ctl/ctl_auth"
	"github.com/gogu-x/gogs/game/play/internal/ctl/ctl_battle"
	"github.com/gogu-x/gogs/game/play/internal/ctl/ctl_cultivation"
	"github.com/gogu-x/gogs/game/play/internal/ctl/ctl_equipment"
	"github.com/gogu-x/gogs/game/play/internal/ctl/ctl_gm"
	"github.com/gogu-x/gogs/game/play/internal/ctl/ctl_guild"
	"github.com/gogu-x/gogs/game/play/internal/ctl/ctl_ladder"
	"github.com/gogu-x/gogs/game/play/internal/ctl/ctl_multirealm"
	"github.com/gogu-x/gogs/game/play/internal/ctl/ctl_realm"
	"github.com/gogu-x/gogs/game/play/internal/ctl/ctl_room"
	"github.com/gogu-x/gogs/game/play/internal/ctl/ctl_souljade"
	"github.com/gogu-x/gogs/game/play/internal/ctl/ctl_talent"
	"github.com/gogu-x/gogs/game/play/internal/ctl/ctl_task"
)

// InitRoutes 注册单个玩家角色的全部业务路由，各模块在自己的 Register 中注册消息。
func InitRoutes(actor *core.PlayerActor) {
	ctl_auth.Register(actor)
	ctl_assets.Register(actor)
	ctl_gm.Register(actor)
	ctl_battle.Register(actor)
	ctl_realm.Register(actor)
	ctl_room.Register(actor)
	ctl_multirealm.Register(actor)
	ctl_ladder.Register(actor)
	ctl_equipment.Register(actor)
	ctl_souljade.Register(actor)
	ctl_talent.Register(actor)
	ctl_cultivation.Register(actor)
	ctl_task.Register(actor)
	ctl_guild.Register(actor)
	ctl_actv.Register(actor)
}
