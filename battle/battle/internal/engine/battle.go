package engine

import (
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
)

// Battle 组装同一场战斗的运行模块，管理开战和胜负判定。
type Battle struct {
	UnitManager
	Timeline
	ActionExecutor
	SkillSystem
	Settlement
	StatusSystem
	BattleReport

	setup Setup
	rng   *RNG

	finalOutcome pb.BattleOutcome
	done         bool
}

// newRuntime 为开场和增援预演创建独立的战斗环境，所有模块只引用所属战斗。
func newRuntime(setup Setup) *Battle {
	b := &Battle{setup: setup, rng: NewRNG(setup.Seed)}
	b.UnitManager = UnitManager{battle: b, byID: make(map[string]*unit, len(setup.Units))}
	b.Timeline.battle = b
	b.ActionExecutor.battle = b
	b.SkillSystem.battle = b
	b.Settlement.battle = b
	b.StatusSystem.battle = b
	b.BattleReport.battle = b
	return b
}

// defaultDurationMS 为未指定时长的战斗提供三分钟上限。
const defaultDurationMS int64 = 180000

// NewBattle 使用 BattleActor 传入的运行时数据创建战斗。
func NewBattle(setup Setup) (*Battle, error) {
	b, err := PrepareBattle(setup)
	if err != nil {
		return nil, err
	}
	b.StartSkills()
	return b, nil
}

// PrepareBattle 创建初始单位并安排状态任务，允许在启动技能监听之前补齐其他初始队员。
func PrepareBattle(setup Setup) (*Battle, error) {
	if setup.Rules.MaxDurationMS == 0 {
		setup.Rules.MaxDurationMS = defaultDurationMS
	}
	if err := setup.validate(); err != nil {
		return nil, err
	}
	if err := setup.Strategies.validate(); err != nil {
		return nil, err
	}
	battle := newRuntime(setup)
	for _, config := range setup.Units {
		actor := newUnit(config, battle.elapsedMS)
		for _, status := range actor.Config.InitialStatus {
			if err := battle.applyStatus(actor, actor, "", status); err != nil {
				return nil, err
			}
		}
		battle.add(actor)
	}
	return battle, nil
}

// ID 返回 Manager 生成的战斗 ID。
func (b *Battle) ID() string { return b.setup.BattleID }

// outcome 根据双方存活情况判断战斗是否结束及胜负。
func (b *Battle) outcome() (pb.BattleOutcome, bool) {
	attackerAlive := b.teamAlive(pb.BattleTeam_BATTLE_TEAM_ATTACKER)
	defenderAlive := b.teamAlive(pb.BattleTeam_BATTLE_TEAM_DEFENDER)
	switch {
	case attackerAlive && defenderAlive:
		return pb.BattleOutcome_BATTLE_OUTCOME_UNSPECIFIED, false
	case attackerAlive:
		return pb.BattleOutcome_BATTLE_OUTCOME_ATTACKER_WIN, true
	case defenderAlive:
		return pb.BattleOutcome_BATTLE_OUTCOME_DEFENDER_WIN, true
	default:
		return pb.BattleOutcome_BATTLE_OUTCOME_DRAW, true
	}
}

// InputDone 表示输入驱动战斗已决出结果或达到时长上限。
func (b *Battle) InputDone() bool { return b.done }

// Surrender 由指定阵营主动认输并立即标记对局结束；若已结束则返回 false。
func (b *Battle) Surrender(losingTeam pb.BattleTeam) bool {
	if b.done {
		return false
	}
	switch losingTeam {
	case pb.BattleTeam_BATTLE_TEAM_ATTACKER:
		b.finalOutcome = pb.BattleOutcome_BATTLE_OUTCOME_DEFENDER_WIN
	case pb.BattleTeam_BATTLE_TEAM_DEFENDER:
		b.finalOutcome = pb.BattleOutcome_BATTLE_OUTCOME_ATTACKER_WIN
	default:
		return false
	}
	b.done = true
	return true
}

// checkInputEnd 检查即时战斗是否已满足结束条件。
func (b *Battle) checkInputEnd() {
	if outcome, done := b.outcome(); done {
		b.finalOutcome = outcome
		b.done = true
	}
}

// RNG is SplitMix64: all operations are explicitly uint64 and platform independent.
type RNG struct{ state uint64 }

// NewRNG 按指定种子创建可复现的随机数生成器。
func NewRNG(seed uint64) *RNG { return &RNG{state: seed} }

// Uint64 推进随机状态并返回下一个随机数。
func (r *RNG) Uint64() uint64 {
	r.state += 0x9e3779b97f4a7c15
	z := r.state
	z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
	z = (z ^ (z >> 27)) * 0x94d049bb133111eb
	return z ^ (z >> 31)
}

// Permille 生成零到九百九十九之间的千分比判定值。
func (r *RNG) Permille() int64 { return int64(r.Uint64() % 1000) }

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
func (m *UnitManager) ScheduleSnapshot() (int64, []UnitSchedule) {
	units := make([]UnitSchedule, 0, len(m.units))
	for _, u := range m.units {
		schedule := UnitSchedule{
			ID: u.Config.InstanceID, Team: u.Config.Team, HP: u.HP, MaxHP: u.Config.MaxHP, Alive: u.alive(),
			GuardUntilMS: u.guardUntil, GuardReadyMS: u.guardReady, Windup: u.windup != nil,
			Stunned:  m.battle.hasStatus(u, pb.StatusType_STATUS_TYPE_STUN),
			Silenced: m.battle.hasStatus(u, pb.StatusType_STATUS_TYPE_SILENCE),
		}

		schedule.ReadyMS = u.ready
		if last := u.last; last != nil {
			schedule.Sequence = last.GetSequence()
			schedule.LastCode = last.GetCode()
			schedule.LastCurrentMS = last.GetCurrentMs()
			schedule.LastReadyMS = last.GetReadyMs()
		}
		units = append(units, schedule)
	}
	return m.battle.elapsedMS, units
}
