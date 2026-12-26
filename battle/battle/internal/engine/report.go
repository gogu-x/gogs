package engine

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
	"slices"
)

// BattleReport 维护本场战报顺序、增量读取游标与终局结果。结算模块负责实际战斗状态的变更。
type BattleReport struct {
	battle   *Battle
	events   []*pb.BattleEvent
	emitted  int
	finished bool
	cached   Result
}

// appendEvent 按本场战报顺序分配连续序号。
func (r *BattleReport) appendEvent(event *pb.BattleEvent) {
	event.Sequence = uint64(len(r.events) + 1)
	r.events = append(r.events, event)
}

// mergeReport 仅在增援成功后接收暂存的入场与状态事件，并按本场序号续写。
func (r *BattleReport) mergeReport(staged *BattleReport) {
	for _, event := range staged.events {
		r.appendEvent(event)
	}
}

// eventInfo 承载战斗事件的结构化效果、状态和原因信息。
type eventInfo struct {
	EffectType  pb.EffectType
	StatusType  pb.StatusType
	Critical    bool
	BasicAttack bool
	Reason      pb.BattleEventReason
	Outcome     pb.BattleOutcome
}

// emit 记录本场战斗产生的事件。
func (r *BattleReport) emit(
	kind pb.BattleEventType, actor, target, skill, status string,
	amount, before, after int64, info eventInfo, targetIDs []string,
) *pb.BattleEvent {
	event := &pb.BattleEvent{
		Action: r.battle.action, ElapsedMs: r.battle.elapsedMS, Type: kind,
		ActorId: actor, TargetId: target, SkillId: skill, StatusId: status,
		Amount: amount, HpBefore: before, HpAfter: after,
		EffectType: info.EffectType, StatusType: info.StatusType, Critical: info.Critical,
		BasicAttack: info.BasicAttack, Reason: info.Reason, Outcome: info.Outcome,
		TargetIds: slices.Clone(targetIDs),
	}
	r.appendEvent(event)
	return event
}

// SnapshotCursor 返回当前快照覆盖的末条事件序号及战斗时刻，不推进读取游标。
func (r *BattleReport) SnapshotCursor() (uint64, int64) {
	return uint64(len(r.events)), r.battle.elapsedMS
}

// Flush 返回上次读取后新增的事件，返回值与完整战报共享只读事件。
func (r *BattleReport) Flush() []*pb.BattleEvent {
	return r.flushSince(r.emitted)
}

// flushSince 从批次起点截取事件并更新游标，限制容量以免调用方追加时覆盖后续事件。
func (r *BattleReport) flushSince(start int) []*pb.BattleEvent {
	r.emitted = len(r.events)
	return r.events[start:r.emitted:r.emitted]
}

// Finalize 追加唯一的结束事件并缓存完整结果，用于战报回放与重发。
func (r *BattleReport) Finalize() (Result, error) {
	if r.finished {
		return r.cached, nil
	}
	b := r.battle
	if !b.done {
		if value, done := b.outcome(); done {
			b.finalOutcome = value
		}
	}
	totalActions := b.action
	b.action = 0
	r.emit(pb.BattleEventType_BATTLE_EVENT_TYPE_BATTLE_ENDED, "", "", "", "", 0, 0, 0,
		eventInfo{Outcome: b.finalOutcome}, nil)
	result := Result{
		BattleID: b.setup.BattleID, BattleType: b.setup.BattleType,
		Outcome: b.finalOutcome, ElapsedMs: b.elapsedMS, TotalActions: totalActions,
		Units: b.UnitResults(), Events: slices.Clone(r.events),
	}
	checksum, err := resultChecksum(result)
	if err != nil {
		r.events = r.events[:len(r.events)-1]
		return Result{}, err
	}
	result.Checksum = checksum
	r.cached, r.finished = result, true
	return result, nil
}

// reportStatusApplied 为新增和续期状态统一标注技能来源，并按触发批次合并提示。
func (r *BattleReport) reportStatusApplied(target *unit, status StatusInstance, passive *passiveReport) *pb.BattleEvent {
	report := r.emitStatus(pb.BattleEventType_BATTLE_EVENT_TYPE_STATUS_APPLIED, target, status)
	if aura := status.Config.phase; aura != nil {
		r.appendSkillPrompt(report, aura.id)
	} else {
		passive.record(report)
	}
	return report
}

// emitStatus 记录施加、刷新或移除事件，客户端通过实例编号区分同名状态。
func (r *BattleReport) emitStatus(kind pb.BattleEventType, target *unit, status StatusInstance) *pb.BattleEvent {
	event := r.emit(
		kind, status.SourceID, target.Config.InstanceID, status.SkillID, status.Config.ID,
		0, target.HP, target.HP,
		eventInfo{EffectType: pb.EffectType_EFFECT_TYPE_APPLY_STATUS, StatusType: status.Config.Kind}, nil,
	)
	setStatusEvent(event, status)
	return event
}

// setStatusEvent 保留状态来源和版本，周期与移除事件不重复提示被动。
func setStatusEvent(event *pb.BattleEvent, status StatusInstance) {
	event.PassiveId = status.PassiveID
	event.StatusInstanceId = status.InstanceID
	event.StatusExpireMs = status.ExpireMs
	event.StatusVersion = status.Version
}

// reportSkill 为阶段技能的直接效果记录来源，持续效果从状态实例读取来源。
func (r *BattleReport) reportSkill(report *pb.BattleEvent, id int32) {
	report.PassiveId = id
	r.appendSkillPrompt(report, id)
}

// appendSkillPrompt 同一出手的群体伤害、群疗和附加状态只提示一次，保留每条记录的来源。
func (r *BattleReport) appendSkillPrompt(report *pb.BattleEvent, id int32) {
	if report == nil || slices.Contains(report.TriggeredPassiveIds, id) {
		return
	}
	if report.Action != 0 {
		for i := int(report.Sequence) - 2; i >= 0; i-- {
			previous := r.events[i]
			if previous.Action != report.Action || previous.ElapsedMs != report.ElapsedMs {
				break
			}
			if previous.ActorId == report.ActorId && slices.Contains(previous.TriggeredPassiveIds, id) {
				return
			}
		}
	}
	report.TriggeredPassiveIds = append(report.TriggeredPassiveIds, id)
}

// emitSkillNotice 纯强化优先附在持有者的本次效果上，队友响应没有独立伤害时记录瞬时效果。
func (r *BattleReport) emitSkillNotice(owner, target *unit, id int32) {
	for i := len(r.events) - 1; i >= r.emitted; i-- {
		e := r.events[i]
		if e.Action != r.battle.action || e.ElapsedMs != r.battle.elapsedMS {
			break
		}
		if e.ActorId == owner.Config.InstanceID && e.TargetId == target.Config.InstanceID && e.Type != pb.BattleEventType_BATTLE_EVENT_TYPE_STATUS_REMOVED {
			r.appendSkillPrompt(e, id)
			return
		}
	}
	report := r.emit(pb.BattleEventType_BATTLE_EVENT_TYPE_STATUS_APPLIED, owner.Config.InstanceID, target.Config.InstanceID, "", "", 0, target.HP, target.HP, eventInfo{EffectType: pb.EffectType_EFFECT_TYPE_APPLY_STATUS, StatusType: pb.StatusType_STATUS_TYPE_ATTRIBUTE_MODIFIER}, nil)
	r.reportSkill(report, id)
}

// resultChecksum 根据战斗结果计算用于回放比对的校验值。
func resultChecksum(result Result) (string, error) {
	payload, err := json.Marshal(struct {
		BattleID   string `json:"battle_id"`
		BattleType int32  `json:"battle_type"`
		Outcome    int32  `json:"outcome"`
		ElapsedMs  int64  `json:"elapsed_ms"`
		Units      any    `json:"units"`
		Events     any    `json:"events"`
	}{result.BattleID, int32(result.BattleType), int32(result.Outcome), result.ElapsedMs, result.Units, result.Events})
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(payload)
	return hex.EncodeToString(digest[:]), nil
}

// passiveReport 只在一次被动触发期间共享，群攻和多段效果各自保留来源，共用一次提示。
type passiveReport struct {
	id        int32
	last      *pb.BattleEvent
	announced []int32 // 本次核心已提示的强化和充能被动。
}

// record 给每条直接效果标注来源，在首条效果上提示主被动。
func (p *passiveReport) record(report *pb.BattleEvent) {
	if p == nil || p.id <= 0 {
		return
	}
	report.PassiveId = p.id
	if p.last == nil {
		report.TriggeredPassiveIds = append(report.TriggeredPassiveIds, p.id)
	}
	p.last = report
}

// announce 为没有独立战报的强化或充能追加一次提示，缺少战报不影响效果结算。
func (p *passiveReport) announce(id int32) {
	if p == nil || p.last == nil || slices.Contains(p.announced, id) {
		return
	}
	p.announced = append(p.announced, id)
	p.last.TriggeredPassiveIds = append(p.last.TriggeredPassiveIds, id)
}
