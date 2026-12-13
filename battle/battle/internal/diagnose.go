package internal

import (
	"fmt"
	"strings"
	"time"

	"github.com/gogu-x/gogs/battle/battle/internal/engine"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
	"github.com/gogu-x/tree/tlog"
)

const (
	// stallMessageGapMS 是相邻两条战斗消息处理间隔值得记录的毫秒数。
	stallMessageGapMS = 3000
	// stallSlowMessageMS 是单条战斗消息处理耗时值得记录的毫秒数。
	stallSlowMessageMS = 1000
	// liveIdleWarnMS 是双方存活却连续没有有效出手时触发诊断的毫秒数。
	liveIdleWarnMS int64 = 3000
	// liveIdleLogEveryMS 是停手期间重复输出诊断日志的毫秒间隔。
	liveIdleLogEveryMS int64 = 3000
	// liveWatchdogInterval 是停手看门狗的轮询间隔。
	liveWatchdogInterval = time.Second
)

// watchdogTick 触发一次停手看门狗检查。
type watchdogTick struct{}

// noteMessageStart 记录相邻消息的处理间隔，消息断流时输出战斗调度快照。
// 看门狗自身的唤醒不计入间隔，否则它会掩盖真正的消息断流。
func (a *BattleActor) noteMessageStart(started time.Time, msg interface{}) {
	if _, tick := msg.(*watchdogTick); tick {
		return
	}
	if a.live != nil && a.p.Battle != nil && tlog.Log != nil && !a.lastMessageAt.IsZero() {
		if gap := started.Sub(a.lastMessageAt); gap >= stallMessageGapMS*time.Millisecond {
			tlog.Log.Warn(
				"[战斗/停顿] battleID=%v gapMS=%v elapsedBeforeMS=%v msg=%T units=%s",
				a.p.BattleID, gap.Milliseconds(), a.p.Battle.ElapsedMS(), msg, a.liveScheduleText(),
			)
		}
	}
	a.lastMessageAt = started
}

// noteSlowMessage 在单条消息处理耗时过长时记录类型与耗时，识别投递或计算阻塞。
func (a *BattleActor) noteSlowMessage(started time.Time, msg interface{}) {
	if a.live == nil || a.p.Battle == nil || tlog.Log == nil {
		return
	}
	if cost := time.Since(started); cost >= stallSlowMessageMS*time.Millisecond {
		tlog.Log.Warn(
			"[战斗/慢处理] battleID=%v costMS=%v elapsedMS=%v msg=%T units=%s",
			a.p.BattleID, cost.Milliseconds(), a.p.Battle.ElapsedMS(), msg, a.liveScheduleText(),
		)
	}
}

// checkLiveIdle 在双方都存活却长时间没有有效出手时输出调度快照，并按间隔重复。
func (a *BattleActor) checkLiveIdle() {
	if a.live == nil || a.p.Battle == nil {
		return
	}
	elapsed, units := a.p.Battle.ScheduleSnapshot()
	since := elapsed - a.live.lastAcceptedMS
	if since < liveIdleWarnMS {
		a.live.nextIdleLogMS = 0
		return
	}
	if a.live.nextIdleLogMS > elapsed {
		return
	}
	attackerAlive, defenderAlive := false, false
	for _, unit := range units {
		if !unit.Alive {
			continue
		}
		if unit.Team == pb.BattleTeam_BATTLE_TEAM_ATTACKER {
			attackerAlive = true
		} else {
			defenderAlive = true
		}
	}
	if !attackerAlive || !defenderAlive {
		return
	}
	a.live.nextIdleLogMS = elapsed + liveIdleLogEveryMS
	if tlog.Log == nil {
		return
	}
	tlog.Log.Warn(
		"[战斗/停手] battleID=%v elapsedMS=%v sinceAcceptedMS=%v robot=%v units=%s",
		a.p.BattleID, elapsed, since, a.live.robotPID.ID != 0, unitScheduleText(units),
	)
}

// markLiveAccepted 记录一次成功出手，并在长时间停手后输出恢复日志。
func (a *BattleActor) markLiveAccepted(ack *pb.BattleInputAck) {
	if a.live == nil {
		return
	}
	elapsed := ack.GetCurrentMs()
	// 重复序号返回的是旧回执，不能把停手基线退回更早的时间。
	if elapsed < a.live.lastAcceptedMS {
		return
	}
	if idle := elapsed - a.live.lastAcceptedMS; idle >= liveIdleWarnMS && tlog.Log != nil {
		tlog.Log.Warn(
			"[战斗/恢复] battleID=%v unit=%v elapsedMS=%v idleMS=%v",
			a.p.BattleID, ack.GetUnitId(), elapsed, idle,
		)
	}
	a.live.lastAcceptedMS = elapsed
	a.live.nextIdleLogMS = 0
}

// liveScheduleText 生成当前全部单位出手调度的单行文本。
func (a *BattleActor) liveScheduleText() string {
	if a.p.Battle == nil {
		return ""
	}
	_, units := a.p.Battle.ScheduleSnapshot()
	return unitScheduleText(units)
}

// unitScheduleText 将单位调度快照格式化为单行日志文本。
func unitScheduleText(units []engine.UnitSchedule) string {
	var builder strings.Builder
	for index, unit := range units {
		if index > 0 {
			builder.WriteString(" | ")
		}
		fmt.Fprintf(&builder,
			"id=%s team=%v hp=%d/%d alive=%v ready=%d windup=%v guardUntil=%d guardReady=%d stun=%v silence=%v seq=%d code=%v currentMS=%d readyMS=%d",
			unit.ID, unit.Team, unit.HP, unit.MaxHP, unit.Alive, unit.ReadyMS, unit.Windup,
			unit.GuardUntilMS, unit.GuardReadyMS, unit.Stunned, unit.Silenced,
			unit.Sequence, unit.LastCode, unit.LastCurrentMS, unit.LastReadyMS,
		)
	}
	return builder.String()
}
