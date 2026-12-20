package engine

import pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"

type battleAction struct {
	Actor     *unit
	Skill     SkillConfig
	Targets   []*unit
	TargetIDs []string
	Basic     bool
	Number    uint64 // 举刀与命中共用的原动作编号。
}

// beginAction 为新的出招或架势分配场内单调递增的动作编号。
func (b *Battle) beginAction() {
	b.startedActions++
	b.action = uint64(b.startedActions)
}

// emitActionEvent 统一动作边界与技能事件的角色、生命值和目标关联字段。
func (b *Battle) emitActionEvent(action *battleAction, kind pb.BattleEventType) *pb.BattleEvent {
	actor, ids := action.Actor, action.TargetIDs
	return b.emit(
		kind, actor.Config.InstanceID, firstTarget(ids), action.Skill.ID, "",
		0, actor.HP, actor.HP,
		eventInfo{BasicAttack: kind == pb.BattleEventType_BATTLE_EVENT_TYPE_SKILL_USED && action.Basic}, ids,
	)
}

// startSkill 在成功出手时启动该技能的冷却，随出手事件下发冷却终点和命中时刻。
func (b *Battle) startSkill(action *battleAction) {
	event := b.emitActionEvent(action, pb.BattleEventType_BATTLE_EVENT_TYPE_SKILL_USED)
	event.StartMs = b.elapsedMS
	cooldown := action.Skill.CooldownMS
	if !action.Basic && cooldown == 0 && action.Actor.Config.Team == pb.BattleTeam_BATTLE_TEAM_ATTACKER {
		// 零冷却技能原来受攻速限制，改为只限制本技能，防止同一技能无限连发。
		cooldown = b.attackInterval(action.Actor)
	}
	if !action.Basic && cooldown > 0 {
		ready := skillReadyAt(b.elapsedMS, cooldown)
		action.Actor.skillReadyMS[action.Skill.ID] = ready
		event.SkillReadyMs = ready
	}
	impact := b.elapsedMS + action.Skill.WindupMS
	event.ImpactMs = impact
	event.EndMs = impact
}
