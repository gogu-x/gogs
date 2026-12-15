package combat

import (
	"github.com/gogu-x/gogs/def"
	"github.com/gogu-x/gogs/game/battle"
	"github.com/gogu-x/gogs/game/play/internal/logic/task"
	"github.com/gogu-x/gogs/game/play/internal/player"
	"github.com/gogu-x/gogs/pb/cspb/pb_battle"
)

// PublishBattleWin 在有效玩法的进攻方获胜时为参战玩家推进胜利任务。
func PublishBattleWin(p *player.Player, settlement *battle.Settlement) {
	if !settlement.IsParticipant(p.GetUID()) {
		return
	}
	battleType := settlement.BattleType
	if settlement.Outcome != pb_battle.BattleOutcome_BATTLE_OUTCOME_ATTACKER_WIN ||
		battleType == pb_battle.BattleType_BATTLE_TYPE_UNSPECIFIED ||
		battleType == pb_battle.BattleType_BATTLE_TYPE_TEST {
		return
	}
	task.Publish(p, task.Event{Goal: def.TaskBattleWin, Count: 1, Param: int64(battleType)})
}
