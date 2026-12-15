package ctl_tower

import (
	"github.com/gogu-x/gogs/game/battle"
	"github.com/gogu-x/gogs/game/play/internal/core"
	"github.com/gogu-x/gogs/game/play/internal/logic/tower"
	"github.com/gogu-x/tree/comm"
	"github.com/gogu-x/tree/tlog"
)

// RegisterEvent 注册爬塔模块监听的玩家业务事件。
func RegisterEvent(actor *core.PlayerActor) {
	actor.OnEvent(core.BattleSettled, OnBattleSettled, 0)
}

// OnBattleSettled 校验结算为当前玩家的爬塔胜利后推进一层。
func OnBattleSettled(actor *core.PlayerActor, arg *comm.Arg) {
	value, _ := arg.Get("settlement")
	settlement, ok := value.(*battle.Settlement)
	if !ok || settlement == nil {
		tlog.Log.Error("[ctl_tower/OnBattleSettled] 结算事件缺少结算数据, pid=%v", actor.UID)
		return
	}
	tower.Settle(actor.GetPlayer(), settlement)
}
