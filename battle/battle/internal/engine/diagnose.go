package engine

import (
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
)

// UnitSchedule 是单个单位的出手调度快照，供停手诊断日志使用。
type UnitSchedule struct {
	ID            string            // 单位实例编号。
	Team          pb.BattleTeam     // 所属阵营。
	HP            int64             // 当前生命值。
	MaxHP         int64             // 生命上限。
	Alive         bool              // 是否存活。
	ReadyMS       int64             // 下次可出手的战斗毫秒时间。
	GuardUntilMS  int64             // 架势可格挡的截止时刻。
	GuardReadyMS  int64             // 架势冷却结束时刻。
	Windup        bool              // 是否正在举刀等待命中。
	Stunned       bool              // 是否处于眩晕。
	Silenced      bool              // 是否处于沉默。
	Sequence      uint64            // 最近一次输入序号。
	LastCode      pb_common.ErrCode // 最近一次输入的错误码。
	LastCurrentMS int64             // 最近一次输入处理时的战斗时间。
	LastReadyMS   int64             // 最近一次输入回执给出的下次可出手时间。
}

// ScheduleSnapshot 返回当前战斗时间及全部单位的出手调度，供停手诊断日志使用。
func (b *Battle) ScheduleSnapshot() (int64, []UnitSchedule) {
	units := make([]UnitSchedule, 0, len(b.units))
	for _, u := range b.units {
		schedule := UnitSchedule{
			ID: u.Config.InstanceID, Team: u.Config.Team, HP: u.HP, MaxHP: u.Config.MaxHP, Alive: u.alive(),
			GuardUntilMS: u.guardUntil, GuardReadyMS: u.guardReady, Windup: u.windup != nil,
			Stunned:  b.hasStatus(u, pb.StatusType_STATUS_TYPE_STUN),
			Silenced: b.hasStatus(u, pb.StatusType_STATUS_TYPE_SILENCE),
		}
		if state := b.inputs[u.Config.InstanceID]; state != nil {
			schedule.ReadyMS = state.ready
			if last := state.last; last != nil {
				schedule.Sequence = last.GetSequence()
				schedule.LastCode = last.GetCode()
				schedule.LastCurrentMS = last.GetCurrentMs()
				schedule.LastReadyMS = last.GetReadyMs()
			}
		}
		units = append(units, schedule)
	}
	return b.elapsedMS, units
}
