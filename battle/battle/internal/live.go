package internal

import (
	"context"
	"github.com/gogu-x/gogs/battle/battle/internal/engine"
	"github.com/gogu-x/gogs/battle/robot"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
	common "github.com/gogu-x/gogs/pb/cspb/pb_common"
	"github.com/gogu-x/gogs/pb/sspb"
	"github.com/gogu-x/tree"
	"github.com/gogu-x/tree/tlog"
	"time"
)

// liveBattle 保存单场即时战斗的时钟、玩家控制信息和 AI 调度入口，由 BattleActor 串行维护。
type liveBattle struct {
	start          time.Time                         // 开战时刻的起点，战斗与机器人使用同一时间基准。
	robotPID       tree.PID                          // 本场 AI/托管单位共用的机器人 Actor，零值表示尚未启动。
	statusDueMS    int64                             // 最近安排唤醒的毫秒时间；-1 表示尚未安排或已开始处理该唤醒。
	lastAcceptedMS int64                             // 最近一次成功出手的战斗毫秒时间，供停手诊断使用。
	nextIdleLogMS  int64                             // 下一次允许输出停手诊断的战斗毫秒时间。
	deaths         []string                          // 本批次死亡的单位，按结算顺序通知机器人。
	dropCandidates []string                          // 本批次满足爬塔掉落血线的攻击者，批末再判断是否可以登记。
	offlineSince   map[uint64]time.Time              // 断线玩家的离线起点，用于 30s 重连宽限计时。
	takeoverUnits  map[string]bool                   // 当前因断线超时由自动御剑托管的单单位集合。
	surrenderVotes map[pb.BattleTeam]map[uint64]bool // 按阵营记录的主动认输投票（1v1=1人，3v3=2人，5v5=4人）。
}

// trackDeath 记录致死伤害的目标，等本批结算完成再移出机器人调度。
func (live *liveBattle) trackDeath(ctx engine.EventContext) {
	if ctx.TargetHP == 0 {
		live.deaths = append(live.deaths, ctx.Target.ID)
	}
}

// registerDamageHandlers 在初始状态触发前订阅本场伤害，战报重投不注册。
func (a *BattleActor) registerDamageHandlers() {
	a.p.Battle.OnDamage(a.live.trackDeath)
	if a.p.Request.GetBattleType() == pb.BattleType_BATTLE_TYPE_TOWER {
		a.p.Battle.OnDamage(a.live.trackTowerDrop)
	}
}

// beginLive 在引擎创建后记录初始快照，分配单位控制权，再通知 Game 开战。
func (a *BattleActor) beginLive(ctx tree.Context) {
	b := a.p.Battle
	now := time.Now()
	live := &liveBattle{start: now, statusDueMS: -1}
	a.live = live
	a.registerDamageHandlers()
	units := b.UnitResults()
	a.report = Report{BattleID: a.p.BattleID, UID: a.p.UID, SourceServerID: a.p.Source.ServerID, SourceNodeID: a.p.Source.NodeID, InitialUnits: units, CreatedAt: now.UTC()}
	// 仅对非玩家控制的单位（OwnerUID == 0，如怪物或 AI 镜像）启动机器人调度；双真人 PVP 开局不启机器人。
	var ai *robot.RobotActor
	for i, control := range b.Controls() {
		if units[i].GetOwnerUid() != 0 {
			continue
		}
		if ai == nil {
			ai = robot.New(a.p.BattleID, a.self, now)
		}
		id := control.GetUnitId()
		ai.AddUnit(control, b.UnitPosition(id),
			b.RobotFirstDelay(id), robot.ConfiguredRotation(b.RobotSequence(id)), b.RobotRules(id))
	}
	if ai != nil {
		live.robotPID = tree.SpawnOne(ai)
	}
	for _, m := range a.members {
		a.sendSnapshot(m, false)
	}
	b.StartSkills()
	a.pushLiveEvents(b.Flush())
	if b.InputDone() {
		a.completeLive(ctx)
		return
	}
	a.scheduleStatus()
	a.scheduleWatchdog()
}

// stopRobots 在战斗结算或 Actor 停止时回收本场机器人，清除 PID 以便重复调用。
func (a *BattleActor) stopRobots() {
	if a.live == nil {
		return
	}
	if pid := a.live.robotPID; pid.ID != 0 {
		tree.Stop(pid)
		a.live.robotPID = tree.PID{}
	}
}

// advanceLive 将引擎推进到服务端当前战斗时间，先结算已到期的状态效果。
// 返回 false 时本场已结束或没有可用引擎，调用方应停止处理当前消息。
func (a *BattleActor) advanceLive(ctx tree.Context) bool {
	if a.live == nil || a.p.Battle == nil {
		return false
	}
	b := a.p.Battle
	now := time.Since(a.live.start).Milliseconds()
	a.pushLiveEvents(b.AdvanceClock(now))
	if b.InputDone() {
		a.completeLive(ctx)
		return false
	}
	return true
}

// liveStatus 消费唤醒消息，推进所有已到期状态，并按推进后的队首安排下次唤醒。
func (a *BattleActor) liveStatus(ctx tree.Context) {
	if a.live == nil {
		return
	}
	a.live.statusDueMS = -1
	if a.advanceLive(ctx) {
		a.scheduleStatus()
	}
}

// liveInput 接收玩家或机器人提交的动作。先推进状态，再由引擎按来源阵营校验并结算，
// 使当前时刻已经到期的控制效果或致死伤害能影响这次出手。
func (a *BattleActor) liveInput(ctx tree.Context, req *pb.BattleInputReq, fromRobot bool) {
	if req == nil || req.GetBattleId() != a.p.BattleID {
		return
	}
	var owner *Member
	if fromRobot {
		if a.live != nil && a.p.Battle != nil {
			// 若是真人单位的断线托管指令，但玩家已重连撤回托管，则忽略滞留指令。
			if ctrl := a.p.Battle.ControlByUnit(req.GetUnitId()); ctrl != nil {
				for _, u := range a.p.Battle.UnitResults() {
					if u.GetInstanceId() == req.GetUnitId() && u.GetOwnerUid() != 0 && !a.live.takeoverUnits[req.GetUnitId()] {
						return
					}
				}
			}
		}
	} else {
		owner = a.member(req.GetUID())
		if owner == nil {
			return
		}
		if !owner.owns(req.GetUnitId()) {
			a.p.Notifier.Notify(owner.Source, &pb.BattleInputAck{Uid: owner.UID, BattleId: a.p.BattleID, UnitId: req.GetUnitId(), Sequence: req.GetSequence(), Code: common.ErrCode_INVALID_BATTLE_REQUEST})
			return
		}
		a.clearPlayerOffline(owner)
	}
	if !a.advanceLive(ctx) {
		return
	}
	b := a.p.Battle
	team := b.UnitTeam(req.GetUnitId())
	if team == pb.BattleTeam_BATTLE_TEAM_UNSPECIFIED {
		if fromRobot {
			team = pb.BattleTeam_BATTLE_TEAM_DEFENDER
		} else if owner != nil && owner.Team != pb.BattleTeam_BATTLE_TEAM_UNSPECIFIED {
			team = owner.Team
		} else {
			team = pb.BattleTeam_BATTLE_TEAM_ATTACKER
		}
	}
	ack := b.ApplyInput(req, team)
	if ack.GetCode() == common.ErrCode_OK {
		a.markLiveAccepted(ack)
	}
	a.pushLiveEvents(b.Flush())
	// 过程事件统一经 Game 推送；动作回执单独返回给出手方，用于安排该单位下次行动。
	if fromRobot {
		if pid := a.live.robotPID; pid.ID != 0 {
			ctx.Send(pid, ack)
		}
	} else {

		if err := a.p.Notifier.Notify(owner.Source, ack); err != nil {
			tlog.Log.Warn("[战斗/liveInput] 动作回执投递失败, pid=%v err=%v", a.p.UID, err)
		}
	}
	if b.InputDone() {
		a.completeLive(ctx)
		return
	}
	a.scheduleStatus()
}

// completeLive 停止 AI 调度，汇总并保存战报。保存成功后推送终局事件和结束通知，
// 随后由已有的确认与重试流程处理结果投递。
func (a *BattleActor) completeLive(ctx tree.Context) {
	a.stopRobots()
	b := a.p.Battle
	result, err := b.Finalize()
	if err == nil {
		a.logResult(result)
		a.report.Members = a.members
		a.report.Result = result
		a.report.UpdatedAt = time.Now().UTC()
		err = a.p.Reports.Save(context.Background(), a.report)
	}
	if err != nil {
		tlog.Log.Error("[战斗/completeLive] 保存战报失败, pid=%v err=%v", a.p.UID, err)
		a.finish(ctx)
		return
	}
	a.pushLiveEvents(b.Flush())
	a.p.Battle = nil
	a.pushFinished()
}

// pushLiveEvents 同步死亡单位的调度状态，再转发战斗事件。
func (a *BattleActor) pushLiveEvents(events []*pb.BattleEvent) {
	a.pushLiveEventsTo(a.members, events)
}

// pushLiveEventsTo 同步机器人和掉落，仅向需要增量事件的成员推送。
func (a *BattleActor) pushLiveEventsTo(members []Member, events []*pb.BattleEvent) {
	if pid := a.live.robotPID; pid.ID != 0 {
		for _, id := range a.live.deaths {
			delete(a.live.takeoverUnits, id)
			tree.Send(pid, &robot.UnitRemoved{UnitID: id})
		}
	}
	a.live.deaths = a.live.deaths[:0]
	for _, event := range events {
		a.logEvent(event)
	}
	for _, m := range members {
		a.pushMemberEvents(m, events)
	}
	a.offerTowerDrop(a.live.dropCandidates)
	a.live.dropCandidates = a.live.dropCandidates[:0]
}

// observeRobots 为同批到期的 AI 单位提供当前血量和各自的可用技能。
// RobotActor 根据快照选招和目标；动作返回 BattleActor 后仍按当时的状态校验。
func (a *BattleActor) observeRobots(ctx tree.Context, query *robot.Observe) {
	if !a.advanceLive(ctx) {
		return
	}
	b := a.p.Battle
	view := &robot.DecisionView{Units: b.UnitResults(), Requests: query.Requests, Skills: make(map[string]map[string]pb.TargetRule)}
	for _, req := range query.Requests {
		id := req.GetUnitId()
		view.Skills[id] = b.AvailableSkills(id)
	}
	ctx.Send(a.live.robotPID, view)
}

// reconnectGraceDuration 返回本场配置的掉线重连宽限时长（>0 时启用超时单单位自动御剑托管）。
func (a *BattleActor) reconnectGraceDuration() time.Duration {
	if a.p.Request == nil || a.p.Request.GetReconnectSec() <= 0 {
		return 0
	}
	return time.Duration(a.p.Request.GetReconnectSec()) * time.Second
}

// onPlayerConnection 处理玩家掉线或重连通知：掉线时启动宽限计时，重连时撤销单单位托管。
func (a *BattleActor) onPlayerConnection(_ tree.Context, msg *sspb.BattlePlayerConnectionNtf) {
	if msg == nil || a.live == nil || a.p.Battle == nil || msg.GetBattleId() != a.p.BattleID {
		return
	}
	m := a.member(msg.GetUid())
	if m == nil {
		return
	}
	if msg.GetOnline() {
		a.clearPlayerOffline(m)
		return
	}
	grace := a.reconnectGraceDuration()
	if grace <= 0 {
		return
	}
	if a.live.offlineSince == nil {
		a.live.offlineSince = make(map[uint64]time.Time)
	}
	if _, exists := a.live.offlineSince[m.UID]; !exists {
		a.live.offlineSince[m.UID] = time.Now()
		a.scheduleReconnectCheck(grace)
	}
}

// clearPlayerOffline 在玩家重连或恢复手动操作时取消离线计时并收回单单位 AI 托管权。
func (a *BattleActor) clearPlayerOffline(m *Member) {
	if a.live == nil || m == nil {
		return
	}
	delete(a.live.offlineSince, m.UID)
	for _, unitID := range m.UnitIDs {
		if a.live.takeoverUnits[unitID] {
			delete(a.live.takeoverUnits, unitID)
			if a.live.robotPID.ID != 0 {
				tree.Send(a.live.robotPID, &robot.UnitRemoved{UnitID: unitID})
			}
		}
	}
}

// checkOfflineTakeover 将超过重连宽限期的断线玩家单位逐个交由 RobotActor 自动御剑托管。
func (a *BattleActor) checkOfflineTakeover(ctx tree.Context) {
	if a.live == nil || a.p.Battle == nil || len(a.live.offlineSince) == 0 {
		return
	}
	grace := a.reconnectGraceDuration()
	if grace <= 0 {
		return
	}
	if !a.advanceLive(ctx) {
		return
	}
	now := time.Now()
	var nextDelay time.Duration
	for uid, since := range a.live.offlineSince {
		elapsed := now.Sub(since)
		if elapsed < grace {
			rem := grace - elapsed
			if nextDelay == 0 || rem < nextDelay {
				nextDelay = rem
			}
			continue
		}
		delete(a.live.offlineSince, uid)
		m := a.member(uid)
		if m == nil {
			continue
		}
		a.startUnitTakeover(m)
	}
	if nextDelay > 0 {
		a.scheduleReconnectCheck(nextDelay)
	}
}

// startUnitTakeover 仅接管该断线成员仍存活的单位，不影响同阵营其他队友手操。
func (a *BattleActor) startUnitTakeover(m *Member) {
	if a.live == nil || a.p.Battle == nil || m == nil {
		return
	}
	b := a.p.Battle
	nowMS := time.Since(a.live.start).Milliseconds()
	if a.live.takeoverUnits == nil {
		a.live.takeoverUnits = make(map[string]bool)
	}
	for _, unitID := range m.UnitIDs {
		if !b.UnitAlive(unitID) || a.live.takeoverUnits[unitID] {
			continue
		}
		ctrl := b.ControlByUnit(unitID)
		if ctrl == nil {
			continue
		}
		if a.live.robotPID.ID == 0 {
			ai := robot.New(a.p.BattleID, a.self, a.live.start)
			a.live.robotPID = tree.SpawnOne(ai)
		}
		a.live.takeoverUnits[unitID] = true
		tree.Send(a.live.robotPID, &robot.UnitAdded{
			Control:    ctrl,
			Position:   b.UnitPosition(unitID),
			FirstDelay: nowMS,
			Policy:     robot.ConfiguredRotation(nil),
		})
	}
}

// surrenderThreshold 返回指定阵营触发认输所需的最小成员票数（1v1=1，2-3人=2，4人=3，5人=4）。
func surrenderThreshold(teamCount int) int {
	if teamCount <= 1 {
		return 1
	}
	if teamCount <= 3 {
		return 2
	}
	return teamCount - 1
}

// onSurrender 处理玩家主动认输请求：1v1 立即认输结算，多人对战按同阵营票数阈值触发。
func (a *BattleActor) onSurrender(ctx tree.Context, req *pb.SurrenderBattleReq) {
	ack := &pb.SurrenderBattleAck{
		BattleId: req.GetBattleId(),
		Code:     common.ErrCode_INVALID_BATTLE_REQUEST,
	}
	if req == nil || a.live == nil || a.p.Battle == nil || req.GetBattleId() != a.p.BattleID {
		ctx.Response(ack, nil)
		return
	}
	m := a.member(req.GetUID())
	if m == nil || m.Team == pb.BattleTeam_BATTLE_TEAM_UNSPECIFIED {
		ctx.Response(ack, nil)
		return
	}
	if !a.advanceLive(ctx) {
		ctx.Response(ack, nil)
		return
	}
	if a.live.surrenderVotes == nil {
		a.live.surrenderVotes = make(map[pb.BattleTeam]map[uint64]bool)
	}
	votes := a.live.surrenderVotes[m.Team]
	if votes == nil {
		votes = make(map[uint64]bool)
		a.live.surrenderVotes[m.Team] = votes
	}
	votes[m.UID] = true
	teamSize := 0
	for _, mem := range a.members {
		if mem.Team == m.Team {
			teamSize++
		}
	}
	ack.Code = common.ErrCode_OK
	ctx.Response(ack, nil)

	if len(votes) >= surrenderThreshold(teamSize) && a.p.Battle.Surrender(m.Team) {
		a.completeLive(ctx)
	}
}
