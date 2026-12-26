package engine

import (
	"fmt"
	"github.com/gogu-x/gogs/battle/robot/strategy"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
	"google.golang.org/protobuf/proto"
	"slices"
)

// UnitManager 按入场顺序管理单位，并按实例编号查找单位。
type UnitManager struct {
	battle *Battle
	units  []*unit
	byID   map[string]*unit
}

// add 同步登记遍历顺序、实例索引和技能监听标记。
func (m *UnitManager) add(u *unit) {
	m.units = append(m.units, u)
	m.byID[u.Config.InstanceID] = u
	m.battle.hasPhaseSkills = m.battle.hasPhaseSkills || len(u.phases.effects) > 0
}

type unit struct {
	unitSkills
	unitAction
	grants    []*pb.BattleGrant // 按入账顺序保存，供去重及快照使用。
	Config    UnitConfig
	HP        int64
	enteredMS int64 // 本单位入场时的战斗毫秒数。
	Statuses  []StatusInstance
}

// newUnit 为初始参战单位和中途增援单位建立独立的冷却记录。
func newUnit(config UnitConfig, enteredMS int64) *unit {
	actor := &unit{
		Config: config, HP: config.MaxHP, enteredMS: enteredMS,
	}
	actor.initSkillCooldowns()
	actor.initSkillTriggers()
	return actor
}

// alive 根据当前生命值判断单位是否存活。
func (u *unit) alive() bool { return u.HP > 0 }

// teamAlive 判断指定阵营是否还有存活单位。
func (m *UnitManager) teamAlive(team pb.BattleTeam) bool {
	for _, unit := range m.units {
		if unit.Config.Team == team && unit.alive() {
			return true
		}
	}
	return false
}

// unitView 构造策略读取的单位状态视图。
func (m *UnitManager) unitView(u *unit) UnitView {
	return UnitView{ID: u.Config.InstanceID, Team: u.Config.Team, Position: u.Config.Position, HP: u.HP, MaxHP: u.Config.MaxHP,
		Attack: m.unitAttack(u), Defense: m.unitDefense(u), Alive: u.alive()}
}

// unitAttack 计算单位当前的攻击力。
func (m *UnitManager) unitAttack(u *unit) int64 {
	return max(0, u.Config.Attack+m.battle.unitModifier(u).AttackFlat)
}

// unitDefense 计算单位当前的防御力。
func (m *UnitManager) unitDefense(u *unit) int64 {
	return max(0, u.Config.Defense+m.battle.defenseModifier(u))
}

// unitSpeed 计算单位当前的速度。
func (m *UnitManager) unitSpeed(u *unit) int64 {
	return max(1, u.Config.Speed+m.battle.unitModifier(u).SpeedFlat)
}

// UnitResults 返回当前所有单位的快照。战斗创建时即可调用，
// 让调用方能把参战名单随创建通知一起下发，而不必等到某个单位先行动。
// 注意 Hp/Alive 是"此刻"的值：在战斗开始前调用即为初始状态。
func (m *UnitManager) UnitResults() []*pb.BattleUnitResult {
	units := make([]*pb.BattleUnitResult, 0, len(m.units))
	for _, unit := range m.units {
		units = append(units, unit.snapshot())
	}
	return units
}

// snapshot 返回单位血量、阵营和归属快照，供开场、入场和终局复用。
func (u *unit) snapshot() *pb.BattleUnitResult {
	snapshot := u.healthSnapshot()
	snapshot.ReceivedGrants = append([]*pb.BattleGrant(nil), u.grants...)
	return snapshot
}

// healthSnapshot 提取入场境界、血量、架势及重击状态，供事件和完整快照复用。
func (u *unit) healthSnapshot() *pb.BattleUnitResult {
	config := u.Config
	return &pb.BattleUnitResult{
		OwnerUid: config.OwnerUID, InstanceId: config.InstanceID, Team: config.Team,
		Hp: u.HP, MaxHp: config.MaxHP, Alive: u.alive(),
		Windup: u.windup, GuardUntilMs: u.guardUntil, CounterReady: u.counterReady,
		CultivationRealmId: config.CultivationRealmID,
	}
}

// RobotSequence 返回该单位开战时确定的出招配置。
func (m *UnitManager) RobotSequence(unitID string) []string {
	if actor := m.byID[unitID]; actor != nil {
		return actor.Config.RobotSequence
	}
	return nil
}

// UnitPosition 返回配置站位，用于同一时刻机器人决策排序。
func (m *UnitManager) UnitPosition(unitID string) int32 {
	if actor := m.byID[unitID]; actor != nil {
		return actor.Config.Position
	}
	return 0
}

// UnitTeam 返回指定单位所属阵营，不存在时返回未指定。
func (m *UnitManager) UnitTeam(unitID string) pb.BattleTeam {
	if actor := m.byID[unitID]; actor != nil {
		return actor.Config.Team
	}
	return pb.BattleTeam_BATTLE_TEAM_UNSPECIFIED
}

// UnitAlive 返回指定单位当前是否存活。
func (m *UnitManager) UnitAlive(unitID string) bool {
	if actor := m.byID[unitID]; actor != nil {
		return actor.alive()
	}
	return false
}

// ControlByUnit 返回指定单位当前的控制快照，不存在时返回 nil。
func (m *UnitManager) ControlByUnit(unitID string) *pb.BattleControl {
	if actor := m.byID[unitID]; actor != nil {
		return m.battle.control(actor)
	}
	return nil
}

// RobotFirstDelay 返回机器人策略配置的开场等待毫秒数。
func (m *UnitManager) RobotFirstDelay(unitID string) int64 {
	return m.byID[unitID].Config.RobotFirstDelay
}

// RobotRules 返回开战后只读的施法策略。
func (m *UnitManager) RobotRules(id string) []strategy.Rule {
	return m.byID[id].Config.CastRules
}

// AddAttacker 在当前战斗时间加入一个单位。所有初始状态成功创建后才合入本场时间轴。
func (m *UnitManager) AddAttacker(config UnitConfig, started bool) error {
	if m.battle.done || m.battle.finished || config.Team != pb.BattleTeam_BATTLE_TEAM_ATTACKER {
		return fmt.Errorf("当前战斗无法入场")
	}
	for _, existing := range m.units {
		if existing.Config.Team == config.Team && existing.Config.Position >= config.Position {
			config.Position = existing.Config.Position + 1
		}
	}
	setup := m.battle.setup
	setup.Units = append(setup.Units[:len(setup.Units):len(setup.Units)], config)
	if err := setup.validate(); err != nil {
		return err
	}
	u := newUnit(config, m.battle.elapsedMS)
	staged := newRuntime(setup)
	staged.elapsedMS, staged.nextStatus = m.battle.elapsedMS, m.battle.nextStatus
	staged.hasPhaseSkills = m.battle.hasPhaseSkills || len(u.phases.effects) > 0
	if started {
		event := staged.emit(pb.BattleEventType_BATTLE_EVENT_TYPE_UNIT_JOINED, config.InstanceID, "", "", "", 0, 0, u.HP, eventInfo{}, nil)
		event.JoinedUnit = u.snapshot()
	}
	for _, status := range config.InitialStatus {
		if err := staged.applyStatus(u, u, "", status); err != nil {
			return err
		}
	}
	m.battle.setup.Units = setup.Units
	m.add(u)
	m.battle.nextStatus = staged.nextStatus
	m.battle.mergeTimeline(&staged.Timeline)
	m.battle.mergeReport(&staged.BattleReport)
	if m.battle.listeners != nil {
		m.battle.bindSkills(u)
		m.battle.notifyInitialStatuses(u)
		m.battle.checkInputEnd()
	}
	return nil
}

// CheckGrant 校验目标及发放编号，区分已处理的重投和编号冲突。
func (m *UnitManager) CheckGrant(id string, grant *pb.BattleGrant) (bool, error) {
	actor := m.byID[id]
	if actor == nil || grant.GetGrantId() == "" || grant.GetEffect() == nil {
		return false, fmt.Errorf("无效的目标或发放编号")
	}
	if received := m.ReceivedGrant(id, grant.GetGrantId()); received != nil {
		if proto.Equal(received, grant) {
			return true, nil
		}
		return false, fmt.Errorf("发放编号与既有记录冲突")
	}
	if m.battle.done || m.battle.finished || !actor.alive() {
		return false, fmt.Errorf("目标已退场")
	}
	return false, nil
}

// ApplyGrant 在本场邮箱中应用已编译的增益，保留伤血、技能冷却、状态及行动进度。
func (m *UnitManager) ApplyGrant(
	id string, grant *pb.BattleGrant, config *UnitConfig, status *StatusConfig,
) error {
	if done, err := m.CheckGrant(id, grant); done || err != nil {
		return err
	}
	actor := m.byID[id]
	before, interval := actor.HP, m.battle.attackInterval(actor)
	if status != nil {
		if err := m.battle.applyStatus(actor, actor, "", *status); err != nil {
			return err
		}
	} else {
		if err := m.updateGrantLoadout(actor, config); err != nil {
			return err
		}
		m.battle.adjustReady(actor, interval)
	}
	received := proto.Clone(grant).(*pb.BattleGrant)
	actor.grants = append(actor.grants, received)
	event := m.battle.emit(pb.BattleEventType_BATTLE_EVENT_TYPE_GRANT_APPLIED, id, id, "", "", 0, before, actor.HP, eventInfo{}, nil)
	event.Grant = received
	event.UpdatedUnit = actor.healthSnapshot()
	event.UpdatedControl = m.battle.control(actor)
	m.battle.checkInputEnd()
	return nil
}

// updateGrantLoadout 校验装备技能与原有被动的兼容性，通过后原子替换战中属性。
func (m *UnitManager) updateGrantLoadout(actor *unit, config *UnitConfig) error {
	next := actor.Config
	if config == nil || config.MaxHP < next.MaxHP || config.Speed < 1 || config.Attack < 0 || config.Defense < 0 {
		return fmt.Errorf("无效的角色增益属性")
	}
	missing := next.MaxHP - actor.HP
	next.MaxHP, next.Attack, next.Defense, next.Speed = config.MaxHP, config.Attack, config.Defense, config.Speed
	next.DamageModifiers = config.DamageModifiers
	next.Skills = next.Skills.WithActive(config.Skills.Active())
	next.CarriedItems = config.CarriedItems
	setup := m.battle.setup
	setup.Units = slices.Clone(setup.Units)
	for i, unit := range setup.Units {
		if unit.InstanceID == next.InstanceID {
			setup.Units[i] = next
			break
		}
	}
	if err := setup.validate(); err != nil {
		return err
	}
	m.battle.setup = setup
	actor.Config = next
	actor.initSkillCooldowns()
	m.battle.adjustHPForGrant(actor, missing)
	return nil
}

// ReceivedGrant 查找当前单位已入账的发放记录。
func (m *UnitManager) ReceivedGrant(unitID, id string) *pb.BattleGrant {
	if actor := m.byID[unitID]; actor != nil {
		for _, received := range actor.grants {
			if received.GetGrantId() == id {
				return received
			}
		}
	}
	return nil
}
