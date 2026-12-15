package tower

import (
	"github.com/gogu-x/gogs/game/battle"
	"github.com/gogu-x/gogs/game/play/internal/player"
	"github.com/gogu-x/gogs/pb/cspb/pb_battle"
	"github.com/gogu-x/tree/tlog"
)

// Settle 在当前玩家参与的爬塔战斗获胜时推进一层并标记存盘。
func Settle(p *player.Player, settlement *battle.Settlement) {
	if settlement == nil || settlement.BattleType != pb_battle.BattleType_BATTLE_TYPE_TOWER ||
		settlement.Outcome != pb_battle.BattleOutcome_BATTLE_OUTCOME_ATTACKER_WIN {
		return
	}
	uid, mgr := p.GetUID(), p.GetTowerMgr()
	if mgr == nil || !settlement.IsParticipant(uid) {
		tlog.Log.Error(
			"[tower/Settle] 爬塔数据不可用或结算不包含当前玩家, pid=%v battleID=%v",
			uid, settlement.BattleID,
		)
		return
	}
	before, after := mgr.Advance()
	p.MarkDirty()
	tlog.Log.Info(
		"[tower/Settle] 玩家爬塔进度已更新, pid=%v before=%v after=%v battleID=%v",
		uid, before, after, settlement.BattleID,
	)
}
