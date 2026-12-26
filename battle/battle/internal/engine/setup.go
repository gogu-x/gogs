package engine

import (
	"fmt"
	"github.com/gogu-x/gogs/glconf"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
)

// Compiler resolves a battle request and its configuration into an immutable
// engine setup. The engine never reads game configuration during simulation.
type Compiler struct {
	modes             modeRegistry
	roleStats         RoleStatCalculator
	strategies        Strategies
	effectDefinitions EffectDefinitions
}

// New 根据战斗模式注册表创建配置编译器。
func newCompiler(modes modeRegistry) *Compiler {
	registry := make(modeRegistry, len(modes))
	for battleType, rule := range modes {
		if rule != nil {
			registry[battleType] = rule
		}
	}
	return &Compiler{modes: registry, roleStats: configuredRoleStatCalculator{}, strategies: DefaultStrategies(), effectDefinitions: DefaultEffectDefinitions()}
}

// DefaultStrategies 组装引擎使用的内置战斗策略。
func DefaultStrategies() Strategies {
	return Strategies{
		Targets:  DefaultTargetSelector(),
		Skills:   DefaultSkillExecutor{},
		Effects:  DefaultEffectResolver(),
		Statuses: DefaultStatusHandler(),
	}
}

// WithStrategies 使用指定策略覆盖默认实现，未指定的策略沿用默认值。
func (c *Compiler) WithStrategies(strategies Strategies) *Compiler {
	if c == nil {
		return nil
	}
	copy := *c
	defaults := DefaultStrategies()
	if strategies.Targets != nil {
		defaults.Targets = strategies.Targets
	}
	if strategies.Skills != nil {
		defaults.Skills = strategies.Skills
	}
	if strategies.Effects != nil {
		defaults.Effects = strategies.Effects
	}
	if strategies.Statuses != nil {
		defaults.Statuses = strategies.Statuses
	}
	copy.strategies = defaults
	return &copy
}

// NewCompiler 使用内置战斗模式创建配置编译器。
func NewCompiler() *Compiler { return newCompiler(defaultModeRegistry()) }

// Compile 将创建请求和配置编译为本场战斗的初始数据。
func (c *Compiler) Compile(battleID string, seed uint64, request *pb.StartBattleReq) (Setup, error) {
	if request == nil {
		return Setup{}, fmt.Errorf("battle request is required")
	}
	if c == nil {
		return Setup{}, fmt.Errorf("battle config compiler is not initialized")
	}
	battleType := request.GetBattleType()
	rule, ok := c.modes[battleType]
	if !ok {
		return Setup{}, fmt.Errorf("unsupported battle type=%d", battleType)
	}
	scenario, err := rule.Resolve(request)
	if err != nil {
		return Setup{}, err
	}
	battleRule := glconf.GetBattleRuleCfg(int32(battleType))
	if battleRule == nil {
		return Setup{}, fmt.Errorf("battle rule config not found: battle_type=%d", battleType)
	}
	units := make([]UnitConfig, 0, len(scenario.Attackers)+len(scenario.Defenders)+len(scenario.PVPMembers)+4)
	attackerPositions := make(map[int32]struct{}, len(scenario.Attackers))
	opponentPositions := make(map[int32]struct{})
	if len(scenario.PVPMembers) > 0 {
		for _, member := range scenario.PVPMembers {
			team := member.GetTeam()
			if team == pb.BattleTeam_BATTLE_TEAM_UNSPECIFIED {
				team = pb.BattleTeam_BATTLE_TEAM_ATTACKER
			}
			positions := attackerPositions
			if team == pb.BattleTeam_BATTLE_TEAM_DEFENDER {
				positions = opponentPositions
			}
			if monsterID := member.GetMonsterConfigId(); monsterID > 0 {
				pos := nextAvailablePosition(positions, 1)
				unit, err := c.buildMonsterUnit(monsterID, pos, battleType)
				if err != nil {
					return Setup{}, err
				}
				if err := configureMonsterAI(monsterID, &unit); err != nil {
					return Setup{}, err
				}
				unit.Team = team
				unit.OwnerUID = 0
				unit.InstanceID = fmt.Sprintf("bot-%d-%d-%d", int32(team), pos, monsterID)
				positions[pos] = struct{}{}
				units = append(units, unit)
				continue
			}
			unit, err := c.buildRoleUnit(member.GetRole(), team)
			if err != nil {
				return Setup{}, err
			}
			unit.OwnerUID = member.GetUid()
			unit.InstanceID = fmt.Sprintf("player-%d-%s", member.GetUid(), unit.InstanceID)
			unit.GuardEnabled = supportsGuard(battleType)
			unit.Position = nextAvailablePosition(positions, unit.Position)
			positions[unit.Position] = struct{}{}
			units = append(units, unit)
		}
	}
	for _, role := range scenario.Attackers {
		unit, err := c.BuildEncounterRole(role, battleType)
		if err != nil {
			return Setup{}, err
		}
		unit.OwnerUID = request.GetUID()
		if err := addUnitPosition(attackerPositions, unit); err != nil {
			return Setup{}, err
		}
		units = append(units, unit)
	}

	if scenario.MonsterGroupConfigID != 0 {
		boss := isBossEncounter(request)
		members, err := glconf.GetBattleMonsterMembers(scenario.MonsterGroupConfigID)
		if err != nil {
			return Setup{}, err
		}
		for _, member := range members {
			if err := member.GetError(); err != nil {
				return Setup{}, err
			}
			position := member.GetPosition()
			opponentPositions[position] = struct{}{}
			unit, err := c.buildMonsterUnit(member.GetID(), position, battleType)
			if err != nil {
				return Setup{}, err
			}
			if err := configureMonsterAI(member.GetID(), &unit); err != nil {
				return Setup{}, err
			}
			unit.Boss = boss && position == 1
			units = append(units, unit)
		}
	}
	for _, role := range scenario.Defenders {
		unit, err := c.buildRoleUnit(role, pb.BattleTeam_BATTLE_TEAM_DEFENDER)
		if err != nil {
			return Setup{}, err
		}
		if _, duplicate := opponentPositions[unit.Position]; duplicate {
			return Setup{}, fmt.Errorf("duplicate configured defender position=%d", unit.Position)
		}
		opponentPositions[unit.Position] = struct{}{}
		units = append(units, unit)
	}

	return Setup{BattleID: battleID, BattleType: battleType, Seed: seed, Rules: Rules{
		ATBThreshold: battleRule.ATBThreshold, MaxDurationMS: int64(battleRule.MaxDurationMS),
		DamageVariancePermille: battleRule.DamageVariancePermille, CritChancePermille: battleRule.CritChancePermille,
		CritMultiplierPermille: battleRule.CritMultiplierPermille,
	}, Units: units, Strategies: c.strategies}, nil
}

// isBossEncounter 根据玩法或秘境入口对应的实际点位识别首领，同一怪物组也可作为普通遭遇使用。
func isBossEncounter(request *pb.StartBattleReq) bool {
	switch request.GetBattleType() {
	case pb.BattleType_BATTLE_TYPE_BOSS:
		return true
	case pb.BattleType_BATTLE_TYPE_REALM, pb.BattleType_BATTLE_TYPE_MULTI_REALM:
		for _, realm := range glconf.GetAllRealmMapCfg() {
			if realm.GetRealmID() != request.GetRealmId() {
				continue
			}
			for _, point := range glconf.GetAllRealmPointCfg() {
				if point.GetLayoutID() == realm.GetLayoutID() && point.GetPointID() == request.GetRealmPointId() {
					return point.GetKind() == "boss" && point.GetMonsterGroupID() == request.GetMonsterGroupConfigId()
				}
			}
			return false
		}
	}
	return false
}

// BuildRoleUnit 单独编译角色单位，创建整场战斗时通过 Compile 完成完整校验。
func (c *Compiler) BuildRoleUnit(role *pb.Role, team pb.BattleTeam) (UnitConfig, error) {
	return c.buildRoleUnit(role, team)
}

// BuildSkill 单独编译指定配置编号的技能。
func (c *Compiler) BuildSkill(id int32) (SkillConfig, error) { return c.compileSkill(id) }

// addUnitPosition 登记单位站位并检查是否重复。
func addUnitPosition(positions map[int32]struct{}, unit UnitConfig) error {
	if _, exists := positions[unit.Position]; exists {
		return fmt.Errorf("duplicate configured attacker position=%d", unit.Position)
	}
	positions[unit.Position] = struct{}{}
	return nil
}

var defaultCompiler = NewCompiler()

// CompileRequest 直接按默认玩法和配置表将创建请求编译为本场战斗的初始数据。
func CompileRequest(battleID string, seed uint64, request *pb.StartBattleReq) (Setup, error) {
	return defaultCompiler.Compile(battleID, seed, request)
}

// BuildEncounterRole 直接按默认配置表和玩法规则编译单个参战角色。
func BuildEncounterRole(role *pb.Role, battleType pb.BattleType) (UnitConfig, error) {
	return defaultCompiler.BuildEncounterRole(role, battleType)
}

// BuildGrantStatus 直接按默认配置表编译战中授予状态。
func BuildGrantStatus(statusConfigID int32) (StatusConfig, error) {
	return defaultCompiler.BuildGrantStatus(statusConfigID)
}

// BuildGrantRole 直接按默认配置表重新编译领取战中授予后的角色单位。
func BuildGrantRole(base *pb.Role, grant *pb.BattleGrant) (*pb.Role, UnitConfig, error) {
	return defaultCompiler.BuildGrantRole(base, grant)
}

// CalculateRoleAttributes 直接按默认配置表计算角色最终战斗属性。
func CalculateRoleAttributes(role *pb.Role) (RoleAttributes, error) {
	return defaultCompiler.CalculateRoleAttributes(role)
}

// nextAvailablePosition 在多人 PVP 中为同阵营角色顺延分配不冲突的站位编号。
func nextAvailablePosition(positions map[int32]struct{}, desired int32) int32 {
	pos := desired
	if pos <= 0 {
		pos = 1
	}
	for {
		if _, exists := positions[pos]; !exists {
			return pos
		}
		pos++
	}
}

// battleScenario 描述校验并归一后的单场战斗参战双方阵容及怪物组输入。
type battleScenario struct {
	Attackers            []*pb.Role                // 进攻方角色快照列表（PVE 或旧单人 PVP）。
	Defenders            []*pb.Role                // 防守方角色快照列表（旧单人 PVP）。
	PVPMembers           []*pb.InitialBattleMember // NvN 真人 PVP 的双阵营权威成员列表。
	MonsterGroupConfigID int32                     // PVE 怪物组配置编号，PVP 为 0。
}

// modeRule validates the raw create request and reduces it to the participants
// and encounter reference that the config compiler must resolve.
type modeRule interface {
	Resolve(*pb.StartBattleReq) (battleScenario, error)
}

type modeRegistry map[pb.BattleType]modeRule

// defaultModeRegistry 构造内置战斗模式规则表。
func defaultModeRegistry() modeRegistry {
	pve := pveRule{}
	return modeRegistry{
		pb.BattleType_BATTLE_TYPE_TOWER:       pve,
		pb.BattleType_BATTLE_TYPE_BOSS:        pve,
		pb.BattleType_BATTLE_TYPE_STORY:       pve,
		pb.BattleType_BATTLE_TYPE_TEST:        pve,
		pb.BattleType_BATTLE_TYPE_REALM:       realmRule{},
		pb.BattleType_BATTLE_TYPE_MULTI_REALM: multiRealmRule{},
		pb.BattleType_BATTLE_TYPE_PVP:         pvpRule{},
	}
}

type realmRule struct{}

// Resolve 限制秘境为指定入口和怪物点的单人挑战，再按普通怪物组编译。
func (realmRule) Resolve(request *pb.StartBattleReq) (battleScenario, error) {
	if request.GetUID() == 0 || request.GetRealmId() == "" || request.GetRealmPointId() <= 0 ||
		request.GetMonsterGroupConfigId() <= 0 || len(request.GetAttackerRoles()) != 1 ||
		request.GetAllowJoin() || request.GetJoinBattleId() != "" || len(request.GetInitialMembers()) != 0 {
		return battleScenario{}, fmt.Errorf("realm requires one player and a private encounter at a valid map point")
	}
	return (pveRule{}).Resolve(request)
}

type multiRealmRule struct{}

// Resolve 校验多人秘境关联的房间、秘境入口、点位编号与怪物组，允许同房队员中途加入助战。
func (multiRealmRule) Resolve(request *pb.StartBattleReq) (battleScenario, error) {
	if request.GetUID() == 0 || request.GetRoomId() == "" || request.GetRealmId() == "" ||
		request.GetRealmPointId() <= 0 || request.GetMonsterGroupConfigId() <= 0 || len(request.GetAttackerRoles()) != 1 {
		return battleScenario{}, fmt.Errorf("multi-realm requires room id, realm id, point id, monster group and one initiator role")
	}
	return (pveRule{}).Resolve(request)
}

type pveRule struct{}

// Resolve 校验进攻方与怪物组并解析挑战场景。
func (pveRule) Resolve(request *pb.StartBattleReq) (battleScenario, error) {
	if len(request.GetAttackerRoles()) == 0 {
		return battleScenario{}, fmt.Errorf("battle type=%d requires attacker roles", request.GetBattleType())
	}
	if len(request.GetDefenderRoles()) != 0 {
		return battleScenario{}, fmt.Errorf("battle type=%d forbids defender roles", request.GetBattleType())
	}
	if request.GetMonsterGroupConfigId() == 0 {
		return battleScenario{}, fmt.Errorf("battle type=%d requires monster group config id", request.GetBattleType())
	}
	return battleScenario{Attackers: request.GetAttackerRoles(), MonsterGroupConfigID: request.GetMonsterGroupConfigId()}, nil
}

const maxPVPTeamSize = 5

type pvpRule struct{}

// Resolve 校验玩家对战双方阵容：支持经 InitialMembers 传入的 1v1/3v3/5v5 跨服真人及怪物表补位机器人，也兼容旧的单对单 Roles 用例。
func (pvpRule) Resolve(request *pb.StartBattleReq) (battleScenario, error) {
	if request.GetMonsterGroupConfigId() != 0 {
		return battleScenario{}, fmt.Errorf("pvp forbids monster group config id")
	}
	if members := request.GetInitialMembers(); len(members) > 0 {
		if len(request.GetAttackerRoles()) != 0 || len(request.GetDefenderRoles()) != 0 {
			return battleScenario{}, fmt.Errorf("pvp with initial_members forbids attacker_roles and defender_roles")
		}
		seenUID := make(map[uint64]bool, len(members))
		var attackers, defenders, humans int
		for _, m := range members {
			if m == nil {
				return battleScenario{}, fmt.Errorf("pvp initial member is nil")
			}
			if m.GetMonsterConfigId() > 0 {
				if m.GetUid() != 0 || m.GetRole() != nil {
					return battleScenario{}, fmt.Errorf("pvp bot member must not carry uid or role")
				}
			} else {
				if m.GetUid() == 0 || m.GetRole() == nil || m.GetServerId() == 0 || m.GetNodeId() == 0 {
					return battleScenario{}, fmt.Errorf("pvp initial member requires uid, role, server_id and node_id")
				}
				if seenUID[m.GetUid()] {
					return battleScenario{}, fmt.Errorf("pvp duplicate member uid=%d", m.GetUid())
				}
				seenUID[m.GetUid()] = true
				humans++
			}
			switch m.GetTeam() {
			case pb.BattleTeam_BATTLE_TEAM_UNSPECIFIED, pb.BattleTeam_BATTLE_TEAM_ATTACKER:
				attackers++
			case pb.BattleTeam_BATTLE_TEAM_DEFENDER:
				defenders++
			default:
				return battleScenario{}, fmt.Errorf("pvp invalid member team=%d", m.GetTeam())
			}
		}
		if humans == 0 {
			return battleScenario{}, fmt.Errorf("pvp requires at least one human player")
		}
		if attackers == 0 || defenders == 0 || attackers > maxPVPTeamSize || defenders > maxPVPTeamSize {
			return battleScenario{}, fmt.Errorf("pvp requires 1..%d members per team, got %d vs %d", maxPVPTeamSize, attackers, defenders)
		}
		return battleScenario{PVPMembers: members}, nil
	}
	if len(request.GetAttackerRoles()) != 1 || len(request.GetDefenderRoles()) != 1 {
		return battleScenario{}, fmt.Errorf("pvp requires exactly one attacker role and one defender role")
	}
	return battleScenario{Attackers: request.GetAttackerRoles(), Defenders: request.GetDefenderRoles()}, nil
}

// supportsGuard 为爬塔、单人/多人秘境和首领战的玩家开放基础防守动作。
func supportsGuard(battleType pb.BattleType) bool {
	return battleType == pb.BattleType_BATTLE_TYPE_TOWER || battleType == pb.BattleType_BATTLE_TYPE_BOSS ||
		battleType == pb.BattleType_BATTLE_TYPE_REALM || battleType == pb.BattleType_BATTLE_TYPE_MULTI_REALM
}

// BuildEncounterRole 编译初始或增援玩家，并按本场玩法授予防守动作。
func (c *Compiler) BuildEncounterRole(role *pb.Role, battleType pb.BattleType) (UnitConfig, error) {
	unit, err := c.BuildJoinedRole(role)
	if err == nil {
		unit.GuardEnabled = supportsGuard(battleType)
	}
	return unit, err
}
