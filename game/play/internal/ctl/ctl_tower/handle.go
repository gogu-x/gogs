package ctl_tower

import (
	"github.com/gogu-x/gogs/game/battle"
	"github.com/gogu-x/gogs/game/play/internal/core"
	"github.com/gogu-x/gogs/game/play/internal/ctl/ctl_battle"
	"github.com/gogu-x/gogs/game/play/internal/player/tower"
	"github.com/gogu-x/gogs/pb/cspb/pb_battle"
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
	if !checkSettlement(actor.GetPlayer(), settlement) {
		return
	}
	before, after := tower.Advance(actor.GetPlayer())
	tlog.Log.Info("[ctl_tower/OnBattleSettled] 玩家爬塔进度已更新, pid=%v before=%v after=%v battleID=%v", actor.UID, before, after, settlement.BattleID)
}

// checkSettlement 判断结算是否为当前玩家参与的爬塔胜利，其他战斗类型和失败结果不推进进度。
func checkSettlement(p tower.Player, settlement *battle.Settlement) bool {
	if settlement.BattleType != pb_battle.BattleType_BATTLE_TYPE_TOWER || settlement.Outcome != pb_battle.BattleOutcome_BATTLE_OUTCOME_ATTACKER_WIN {
		return false
	}
	if p.GetTowerMgr() == nil || !ctl_battle.IsParticipant(settlement, p.GetUID()) {
		tlog.Log.Error("[ctl_tower/checkSettlement] 爬塔数据不可用或结算不包含当前玩家, pid=%v battleID=%v", p.GetUID(), settlement.BattleID)
		return false
	}
	return true
}
