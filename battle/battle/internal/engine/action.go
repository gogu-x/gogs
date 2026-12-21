package engine

import (
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
	common "github.com/gogu-x/gogs/pb/cspb/pb_common"
	"math"
	"math/bits"
)

// ActionExecutor 校验并执行动作，维护动作编号、出手进度和命中顺序。
type ActionExecutor struct {
	battle         *Battle
	action         uint64
	startedActions uint64
}

type battleAction struct {
	Actor     *unit
	Skill     SkillConfig
	Targets   []*unit
	TargetIDs []string
	Basic     bool
	Number    uint64 // 举刀与命中共用的原动作编号。
}

// beginAction 为新的出招或架势分配场内单调递增的动作编号。
func (a *ActionExecutor) beginAction() {
	a.startedActions++
	a.action = a.startedActions
}

// emitActionEvent 统一动作边界与技能事件的角色、生命值和目标关联字段。
func (a *ActionExecutor) emitActionEvent(action *battleAction, kind pb.BattleEventType) *pb.BattleEvent {
	actor, ids := action.Actor, action.TargetIDs
	return a.battle.emit(
		kind, actor.Config.InstanceID, firstTarget(ids), action.Skill.ID, "",
		0, actor.HP, actor.HP,
		eventInfo{BasicAttack: kind == pb.BattleEventType_BATTLE_EVENT_TYPE_SKILL_USED && action.Basic}, ids,
	)
}

// startSkill 在成功出手时启动该技能的冷却，随出手事件下发冷却终点和命中时刻。
func (a *ActionExecutor) startSkill(action *battleAction) {
	event := a.emitActionEvent(action, pb.BattleEventType_BATTLE_EVENT_TYPE_SKILL_USED)
	event.StartMs = a.battle.elapsedMS
	event.SkillReadyMs = a.battle.SkillSystem.startCooldown(action)
	impact := a.battle.elapsedMS + action.Skill.WindupMS
	event.ImpactMs = impact
	event.EndMs = impact
}

// attackInterval 根据单位速度计算两次攻击之间的间隔。
func (a *ActionExecutor) attackInterval(actor *unit) int64 {
	speed := a.battle.unitSpeed(actor)
	return max(1, 1+(a.battle.setup.Rules.ATBThreshold-1)/speed)
}

// adjustReady 按当前等待进度折算剩余时间并向上取整，乘积使用双字宽避免溢出。
func (a *ActionExecutor) adjustReady(actor *unit, old int64) {
	if actor.ready <= a.battle.elapsedMS {
		return
	}
	interval := a.attackInterval(actor)
	if old == interval {
		return
	}
	remaining := uint64(actor.ready - a.battle.elapsedMS)
	hi, lo := bits.Mul64(remaining, uint64(interval))
	limit := uint64(math.MaxInt64 - a.battle.elapsedMS)
	if hi >= uint64(old) {
		actor.ready = math.MaxInt64
		return
	}
	wait, rem := bits.Div64(hi, lo, uint64(old))
	if wait >= limit {
		actor.ready = math.MaxInt64
		return
	}
	if rem != 0 {
		wait++
	}
	actor.ready = a.battle.elapsedMS + int64(wait)
}

// impactAction 在命中时校验参战单位并结算技能效果。
func (a *ActionExecutor) impactAction(action *battleAction) {
	actor := action.Actor
	if !actor.alive() {
		a.battle.emit(
			pb.BattleEventType_BATTLE_EVENT_TYPE_ACTION_CANCELLED,
			actor.Config.InstanceID, firstTarget(action.TargetIDs), action.Skill.ID, "",
			0, actor.HP, actor.HP,
			eventInfo{Reason: pb.BattleEventReason_BATTLE_EVENT_REASON_ACTOR_DEAD}, action.TargetIDs,
		)
		return
	}
	if len(action.Targets) == 0 {
		a.battle.emit(
			pb.BattleEventType_BATTLE_EVENT_TYPE_ACTION_CANCELLED,
			actor.Config.InstanceID, "", action.Skill.ID, "",
			0, actor.HP, actor.HP,
			eventInfo{Reason: pb.BattleEventReason_BATTLE_EVENT_REASON_TARGET_DEAD}, action.TargetIDs,
		)
		return
	}
	counter := action.Basic && actor.counterReady
	var hitUnits []*unit
	var heals []healingResult
	bonuses := actor.reservedHits(action.Basic)
	for _, target := range action.Targets {
		if !target.alive() {
			a.battle.emit(
				pb.BattleEventType_BATTLE_EVENT_TYPE_ACTION_CANCELLED,
				actor.Config.InstanceID, target.Config.InstanceID, action.Skill.ID, "",
				0, target.HP, target.HP,
				eventInfo{Reason: pb.BattleEventReason_BATTLE_EVENT_REASON_TARGET_DEAD}, []string{target.Config.InstanceID},
			)
			continue
		}
		hit := strike{blocked: action.Skill.WindupMS > 0 && a.battle.elapsedMS < target.guardUntil, counter: counter, basic: action.Basic, heals: &heals}
		a.battle.SkillSystem.executeSteps(actor, target, action.Skill, action.Skill.CommandSteps(), a.battle.setup.Strategies.Effects, effectSource{hit: &hit})
		// 同一目标受到多段伤害也只记一次有效命中。
		if hit.damaged {
			hitUnits = append(hitUnits, target)
			if len(hitUnits) == 1 {
				a.battle.SkillSystem.onFirstHit(actor, target, &hit, bonuses)
			}
		}
	}
	a.battle.SkillSystem.onActionCompleted(action, hitUnits, heals)
}

// endAction 处理动作结束及后续调度。
func (a *ActionExecutor) endAction(action *battleAction) {
	a.battle.expireStatuses(action.Actor)
	a.emitActionEvent(action, pb.BattleEventType_BATTLE_EVENT_TYPE_ACTION_ENDED)
}

// unitAction 保存单个单位的输入回执、行动进度和架势。
type unitAction struct {
	windup       *pb.BattleWindup // 本单位已锁定目标但尚未落刀的重击。
	guardUntil   int64            // 架势有效期末端，命中时刻严格小于此值才可格挡。
	guardReady   int64            // 架势自身冷却的到期时间。
	counterReady bool             // 已经格挡成功，等待下一次有效普攻。

	ready      int64              // 玩家下次普攻时刻，机器人下次出招时刻。
	last       *pb.BattleInputAck // 全部输入共用的最新序号和回执。
	lastBasic  *pb.BattleInputAck // 玩家普攻和主动技可能同时等待回执，分别保留供重发。
	lastActive *pb.BattleInputAck
}

// Controls 返回客户端和机器人可使用的单位动作资料。
func (a *ActionExecutor) Controls() []*pb.BattleControl {
	var controls []*pb.BattleControl
	for _, actor := range a.battle.units {
		control := a.control(actor)
		controls = append(controls, control)
	}
	return controls
}

// control 生成指定单位当前出手时间、序号及动作的快照。
func (a *ActionExecutor) control(actor *unit) *pb.BattleControl {
	config := actor.Config
	control := &pb.BattleControl{
		EnteredMs: actor.enteredMS,
		CanGuard:  config.GuardEnabled, GuardReadyMs: actor.guardReady,
		UnitId: config.InstanceID, BasicSkill: config.Skills.Basic().ID,
		Attack: a.battle.unitAttack(actor), Defense: a.battle.unitDefense(actor),
		Speed: a.battle.unitSpeed(actor), ActionIntervalMs: a.attackInterval(actor),
		CarriedItems: config.CarriedItems,
	}
	control.NextReadyMs = actor.ready
	control.LastInputSequence = actor.last.GetSequence()
	for _, skill := range config.Skills.Active() {
		control.ActiveSkills = append(control.ActiveSkills, skill.ID)
		if ready := actor.skillReadyMS[skill.ID]; ready > a.battle.elapsedMS {
			if control.SkillReadyMs == nil {
				control.SkillReadyMs = make(map[string]int64)
			}
			control.SkillReadyMs[skill.ID] = ready
		}
	}
	return control
}

// ApplyInput 校验动作所属阵营、序号、冷却和目标并即时结算。
func (a *ActionExecutor) ApplyInput(req *pb.BattleInputReq, team pb.BattleTeam) *pb.BattleInputAck {
	ack := &pb.BattleInputAck{Uid: req.GetUID(), Code: pb_common.ErrCode_INVALID_BATTLE_REQUEST, BattleId: a.battle.ID(), UnitId: req.GetUnitId(), Sequence: req.GetSequence(), CurrentMs: a.battle.elapsedMS}
	actor := a.battle.byID[req.GetUnitId()]
	if actor == nil || req.GetBattleId() != a.battle.ID() || actor.Config.Team != team || req.GetSequence() == 0 {
		return ack
	}
	ack.ReadyMs = actor.ready
	if ack.Sequence <= actor.last.GetSequence() {
		for _, cached := range [...]*pb.BattleInputAck{actor.last, actor.lastBasic, actor.lastActive} {
			if ack.Sequence == cached.GetSequence() {
				return cached
			}
		}
		return ack
	}
	actor.last = ack
	basic := req.GetSkillId() == actor.Config.Skills.Basic().ID
	if team == pb.BattleTeam_BATTLE_TEAM_ATTACKER && req.GetSkillId() != guardSkillID {
		if basic {
			actor.lastBasic = ack
		} else {
			actor.lastActive = ack
		}
	}
	if a.battle.done || !actor.alive() {
		return ack
	}
	if req.GetSkillId() == guardSkillID {
		a.startGuard(actor, req, ack)
		return ack
	}
	// 防守方由机器人按回执逐招调度。玩家主动技只检查自身冷却，不占用普攻。
	usesAttackInterval := basic || team == pb.BattleTeam_BATTLE_TEAM_DEFENDER
	if actor.windup != nil || (usesAttackInterval && a.battle.elapsedMS < actor.ready) {
		return ack
	}
	skill := a.battle.SkillSystem.command(actor, req.GetSkillId())
	if skill == nil {
		return ack
	}
	targets := a.battle.commandTargets(actor, skill.TargetRule, req.GetTargetId())
	if len(targets) == 0 || !a.battle.SkillSystem.commandMatches(actor, targets[0], skill) {
		return ack
	}
	a.beginAction()
	action := &battleAction{Number: a.action, Actor: actor, Skill: *skill, Targets: targets, TargetIDs: targetIDs(targets), Basic: basic}
	if usesAttackInterval {
		actor.ready = a.battle.elapsedMS + a.attackInterval(actor)
	}
	ack.Code = pb_common.ErrCode_OK
	ack.Action = a.action
	ack.ReadyMs = actor.ready
	a.emitActionEvent(action, pb.BattleEventType_BATTLE_EVENT_TYPE_ACTION_STARTED)
	a.battle.tickPeriodic(actor)
	if !actor.alive() || a.battle.restrictions(actor).SkipAction {
		a.emitActionEvent(action, pb.BattleEventType_BATTLE_EVENT_TYPE_ACTION_SKIPPED)
	} else {
		a.startSkill(action)
		if skill.WindupMS > 0 {
			a.startWindup(action)
			ack.ReadyMs = actor.ready
			return ack
		}
		a.impactAction(action)
	}
	a.endAction(action)
	ack.ReadyMs = actor.ready
	a.battle.checkInputEnd()
	return ack
}

const (
	// guardSkillID 是玩家架势输入使用的保留动作编号。
	guardSkillID = "guard"
	// guardWindowMS 是服务端接受架势后可格挡的毫秒数。
	guardWindowMS int64 = 800
	// guardCooldownMS 是两次架势之间的最短毫秒数。
	guardCooldownMS int64 = 3000
)

// startGuard 独立校验架势，推迟下一次普通行动，成功后发布防守状态。
func (a *ActionExecutor) startGuard(actor *unit, req *pb.BattleInputReq, ack *pb.BattleInputAck) {
	now := a.battle.elapsedMS
	if !actor.Config.GuardEnabled || actor.Config.Team != pb.BattleTeam_BATTLE_TEAM_ATTACKER ||
		req.GetTargetId() != "" || now < actor.guardReady || a.battle.restrictions(actor).BlockGuard {
		return
	}
	a.beginAction()
	actor.guardUntil = now + guardWindowMS
	actor.guardReady = now + guardCooldownMS
	actor.ready = max(actor.ready, now+a.attackInterval(actor))
	ack.Code = common.ErrCode_OK
	ack.ReadyMs = actor.ready
	ack.Action = a.action
	id := req.GetUnitId()
	event := a.battle.emit(pb.BattleEventType_BATTLE_EVENT_TYPE_GUARD_STARTED,
		id, id, guardSkillID, "", 0, actor.HP, actor.HP, eventInfo{}, nil)
	event.UpdatedUnit = actor.healthSnapshot()
	event.UpdatedControl = a.control(actor)
}

// startWindup 锁定重击目标直至命中，收刀后才允许机器人提交下一招。
func (a *ActionExecutor) startWindup(action *battleAction) {
	actor := action.Actor
	impact := a.battle.elapsedMS + action.Skill.WindupMS
	actor.windup = &pb.BattleWindup{
		Action: action.Number, SkillId: action.Skill.ID, TargetId: firstTarget(action.TargetIDs),
		StartMs: a.battle.elapsedMS, ImpactMs: impact,
	}
	actor.ready = impact + a.attackInterval(actor)
	a.battle.schedule(&timelineItem{ElapsedMs: impact, Phase: phaseStrikeImpact, Actor: actor, Strike: action})
	if a.battle.hasPhaseSkills && len(action.Targets) > 0 {
		a.battle.onWindupLocked(action.Targets[0])
	}
}

// landStrike 使用原动作编号在命中时刻统一结算；死亡目标不会被重新选取。
func (a *ActionExecutor) landStrike(action *battleAction) {
	previous := a.action
	a.action = action.Number
	action.Actor.windup = nil
	a.impactAction(action)
	a.endAction(action)
	a.action = previous
}

// strike 保存原技能对单个目标的命中情况，各段伤害共用本次格挡和反击判定。
type strike struct {
	basic, critical, forced, guarded bool
	actual                           int64
	heals                            *[]healingResult
	blocked                          bool
	counter                          bool
	damaged                          bool
}

// confirm 在实际扣血后确认命中和防守状态，有战报时一并写入展示字段。
func (hit *strike) confirm(actor, target *unit, report *pb.BattleEvent) {
	hit.damaged = true
	if hit.blocked {
		target.guardUntil = 0
		target.counterReady = true
		if report != nil {
			report.Guarded = true
			report.UpdatedUnit = target.healthSnapshot()
		}
	}
	if hit.counter {
		actor.counterReady = false
		if report != nil {
			report.Counter = true
			report.UpdatedUnit = actor.healthSnapshot()
		}
	}
}
