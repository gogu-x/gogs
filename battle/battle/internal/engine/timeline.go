package engine

import (
	"container/heap"

	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
)

// Timeline 持有战斗时钟和按逻辑毫秒排序的任务，统一推进限时状态与延迟命中。
type Timeline struct {
	battle    *Battle
	timeline  timelineQueue
	elapsedMS int64
}

// unitLess 按站位和实例编号确定单位先后顺序。
func unitLess(left, right *unit) bool {
	if left.Config.Position != right.Config.Position {
		return left.Config.Position < right.Config.Position
	}
	return left.Config.InstanceID < right.Config.InstanceID
}

type timelinePhase uint8

const (
	// 状态先到期，再执行周期效果及动作，避免到期时刻继续享受增益。
	phaseStatusExpire timelinePhase = iota
	// 周期效果在该时刻动作之前执行，按回合效果仍沿用原有时机。
	phaseStatusTick
	// 已到期的重击在同刻状态任务后、新输入前结算。
	phaseStrikeImpact
)

type timelineItem struct {
	ElapsedMs int64
	Phase     timelinePhase
	Actor     *unit
	Strike    *battleAction // 重击任务持有举刀时锁定的技能和目标。

	StatusID      uint64 // 状态任务关联的实例编号。
	StatusVersion uint64 // 入队时的版本，刷新后旧任务自动失效。
}

type timelineQueue []*timelineItem

// Len 返回堆中待调度项的数量。
func (q timelineQueue) Len() int { return len(q) }

// Less 比较两个待调度项的执行优先级。
func (q timelineQueue) Less(i, j int) bool {
	left, right := q[i], q[j]
	if left.ElapsedMs != right.ElapsedMs {
		return left.ElapsedMs < right.ElapsedMs
	}
	if left.Phase != right.Phase {
		return left.Phase < right.Phase
	}
	if left.Actor != right.Actor {
		return unitLess(left.Actor, right.Actor)
	}
	if left.StatusID != right.StatusID {
		return left.StatusID < right.StatusID
	}
	return left.StatusVersion < right.StatusVersion
}

// Swap 交换两个堆元素的位置。
func (q timelineQueue) Swap(i, j int) { q[i], q[j] = q[j], q[i] }

// Push 将新调度项追加到堆尾。
func (q *timelineQueue) Push(value any) { *q = append(*q, value.(*timelineItem)) }

// Pop 取出并移除堆尾的调度项。
func (q *timelineQueue) Pop() any {
	old := *q
	last := old[len(old)-1]
	old[len(old)-1] = nil
	*q = old[:len(old)-1]
	return last
}

// schedule 将任务加入当前战斗的时间线。
func (t *Timeline) schedule(item *timelineItem) { heap.Push(&t.timeline, item) }

// mergeTimeline 在增援单位初始化成功后将它的状态任务合入本场时间线。
func (t *Timeline) mergeTimeline(staged *Timeline) {
	for _, item := range staged.timeline {
		t.schedule(item)
	}
}

// ElapsedMS 返回当前战斗经过的毫秒数。
func (t *Timeline) ElapsedMS() int64 { return t.elapsedMS }

// NextDueMS 返回下一个状态任务、重击命中或战斗截止时刻。
func (t *Timeline) NextDueMS() (int64, bool) {
	if t.battle.done || t.battle.finished {
		return 0, false
	}
	deadline := t.battle.setup.Rules.MaxDurationMS
	if len(t.timeline) == 0 {
		return deadline, true
	}
	return min(deadline, t.timeline[0].ElapsedMs), true
}

// AdvanceClock 按时间顺序结算到期任务。截止时刻优先判平，不执行与之同刻的任务。
func (t *Timeline) AdvanceClock(now int64) []*pb.BattleEvent {
	b := t.battle
	start := b.emitted
	var batch []*pb.BattleEvent
	for {
		next, ok := t.NextDueMS()
		if !ok || next > now {
			break
		}
		t.elapsedMS = next
		if next == b.setup.Rules.MaxDurationMS {
			b.done = true
			b.finalOutcome = pb.BattleOutcome_BATTLE_OUTCOME_DRAW
			break
		}
		item := heap.Pop(&t.timeline).(*timelineItem)
		if item.Phase == phaseStrikeImpact {
			b.landStrike(item.Strike)
		} else {
			b.handleStatusTask(item)
		}
		b.checkInputEnd()
		// 同毫秒的下一个任务不能把提示补到本任务的战报上。
		batch = b.flushSince(start)
	}
	if !b.done && !b.finished {
		t.elapsedMS = max(t.elapsedMS, now)
	}
	return batch
}
