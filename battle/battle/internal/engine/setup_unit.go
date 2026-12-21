package engine

import (
	"fmt"
	"github.com/gogu-x/gogs/battle/robot/strategy"
	"github.com/gogu-x/gogs/glconf"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
	common "github.com/gogu-x/gogs/pb/cspb/pb_common"
	"google.golang.org/protobuf/proto"
	"math"
	"sort"
	"strconv"
)

// buildRoleUnit 根据角色配置和参战数据构建单位。
func (c *Compiler) buildRoleUnit(role *pb.Role, team pb.BattleTeam) (UnitConfig, error) {
	if role == nil || role.GetRoleId() == "" || role.GetRoleConfigId() == 0 {
		return UnitConfig{}, fmt.Errorf("role id and role config id are required")
	}
	config := glconf.GetBattleRoleCfg(role.GetRoleConfigId())
	if config == nil {
		return UnitConfig{}, fmt.Errorf("role battle config not found: role_config_id=%d", role.GetRoleConfigId())
	}
	basic, err := c.commandSkill(config.BasicSkillID, "basic")
	if err != nil {
		return UnitConfig{}, err
	}
	active, triggered, err := c.buildRoleSkills(role, config)
	if err != nil {
		return UnitConfig{}, err
	}
	attributes, err := c.CalculateRoleAttributes(role)
	if err != nil {
		return UnitConfig{}, err
	}
	statuses, err := c.buildInitialStatuses(config.InitialStatusIDs)
	if err != nil {
		return UnitConfig{}, err
	}
	return UnitConfig{
		InstanceID: role.GetRoleId(), Team: team, Position: config.DefaultPosition,
		MaxHP: attributes.MaxHP, Attack: attributes.Attack, Defense: attributes.Defense, Speed: attributes.Speed,
		DamageModifiers: attributes.DamageModifiers,
		Skills:          NewSkillSet(basic, active, triggered), InitialStatus: statuses,
		CultivationRealmID: role.GetCultivationRealmId(),
	}, nil
}

// buildRoleSkills 只编译一次权威技能快照。指令和事件订阅都来自同一技能定义。
func (c *Compiler) buildRoleSkills(role *pb.Role, config *glconf.BattleRoleCfg) ([]SkillConfig, []SkillConfig, error) {
	var active, triggered []SkillConfig
	seen := make(map[int32]bool)
	cores := make(map[pb.EffectType]bool)
	for _, entry := range role.GetSkills() {
		// 下发的是技能档位编号，同一技能的不同档位视为重复携带。
		id := entry.GetSkillConfigId()
		if id <= 0 {
			return nil, nil, fmt.Errorf("角色 %s 技能 %d 无效", role.GetRoleId(), id)
		}
		skill, err := c.compileSkill(id)
		if err != nil {
			return nil, nil, fmt.Errorf("角色 %s 技能 %d: %w", role.GetRoleId(), id, err)
		}
		if seen[skill.ConfigID] {
			return nil, nil, fmt.Errorf("角色 %s 技能 %d 重复", role.GetRoleId(), skill.ConfigID)
		}
		seen[skill.ConfigID] = true
		switch skill.CastRule {
		case "active":
			active = append(active, skill)
		case "passive":
			for _, rule := range skill.Triggers {
				if rule.Charge != nil {
					core := rule.Steps[0].Direct
					if cores[core.Kind] {
						return nil, nil, fmt.Errorf("角色 %s 重复携带积攒类型 %d", role.GetRoleId(), core.Kind)
					}
					cores[core.Kind] = true
				}
			}
			triggered = append(triggered, skill)
		default:
			return nil, nil, fmt.Errorf("角色 %s 的普攻由角色表指定，不能额外挂载 %d", role.GetRoleId(), id)
		}
	}
	if len(active) == 0 && config != nil {
		for _, id := range config.ActiveSkillIDs {
			skill, err := c.commandSkill(id, "active")
			if err != nil {
				return nil, nil, err
			}
			if seen[id] {
				return nil, nil, fmt.Errorf("角色默认技能 %d 重复", id)
			}
			seen[id] = true
			active = append(active, skill)
		}
	}
	return active, triggered, nil
}

// commandSkill 校验角色、装备和怪物配置指定的技能是否允许该操作。
func (c *Compiler) commandSkill(id int32, cast string) (SkillConfig, error) {
	s, err := c.compileSkill(id)
	if err == nil && s.CastRule != cast {
		return SkillConfig{}, fmt.Errorf("技能 %d 不能用于 %s 操作", id, cast)
	}
	return s, err
}

// applyRoleEquips 读取装备配置并计算角色参战属性。
func (c *Compiler) applyRoleEquips(role *pb.Role, config *glconf.BattleRoleCfg) (RoleAttributes, error) {
	equips := make([]*glconf.BattleEquipCfg, 0, len(role.GetEquips()))
	for _, roleEquip := range role.GetEquips() {
		if roleEquip == nil {
			return RoleAttributes{}, fmt.Errorf("role id=%s has nil equip", role.GetRoleId())
		}
		equip := glconf.GetBattleEquipCfg(roleEquip.GetEquipConfigId())
		if equip == nil {
			return RoleAttributes{}, fmt.Errorf("equip battle config not found: equip_config_id=%d", roleEquip.GetEquipConfigId())
		}
		equips = append(equips, equip)
	}
	if c.roleStats == nil {
		return RoleAttributes{}, fmt.Errorf("battle role stat calculator is not configured")
	}
	return c.roleStats.Calculate(role, config, equips)
}

// buildMonsterUnit 根据怪物配置构建参战单位。
func (c *Compiler) buildMonsterUnit(monsterID, position int32, battleType pb.BattleType) (UnitConfig, error) {
	config := glconf.GetBattleMonsterCfg(monsterID)
	if config == nil {
		return UnitConfig{}, fmt.Errorf("monster battle config not found: monster_config_id=%d", monsterID)
	}
	basic, err := c.commandSkill(config.BasicSkillID, "basic")
	if err != nil {
		return UnitConfig{}, err
	}
	active := make([]SkillConfig, 0, len(config.ActiveSkillIDs))
	for _, id := range config.ActiveSkillIDs {
		skill, err := c.commandSkill(id, "active")
		if err != nil {
			return UnitConfig{}, err
		}
		if supportsGuard(battleType) {
			skill.WindupMS = skill.MonsterWindupMS
		}
		active = append(active, skill)
	}
	statuses, err := c.buildInitialStatuses(config.InitialStatusIDs)
	if err != nil {
		return UnitConfig{}, err
	}
	instanceID := "monster-" + strconv.Itoa(int(monsterID)) + "-" + strconv.Itoa(int(position))
	return UnitConfig{
		InstanceID: instanceID, Team: pb.BattleTeam_BATTLE_TEAM_DEFENDER, Position: position,
		MaxHP: config.MaxHP, Attack: config.Attack, Defense: config.Defense, Speed: config.Speed,
		Skills: NewSkillSet(basic, active, nil), InitialStatus: statuses,
		CultivationRealmID: config.CultivationRealmID,
	}, nil
}

// buildInitialStatuses 编译单位入场时携带的状态。
func (c *Compiler) buildInitialStatuses(ids []int32) ([]StatusConfig, error) {
	statuses := make([]StatusConfig, 0, len(ids))
	for _, id := range ids {
		status, err := c.buildStatus(id)
		if err != nil {
			return nil, err
		}
		statuses = append(statuses, status)
	}
	return statuses, nil
}

// buildStatus 将状态配置转换为引擎状态。
func (c *Compiler) buildStatus(id int32) (StatusConfig, error) {
	config := glconf.GetBattleStatusCfg(id)
	if config == nil {
		return StatusConfig{}, fmt.Errorf("battle status config not found: status_config_id=%d", id)
	}
	modifiers := glconf.GetBattleStatusAttributes(config)
	status := StatusConfig{
		ID: strconv.Itoa(int(config.CfgID)), Kind: pb.StatusType(config.Kind),
		DurationTurns: int(config.DurationTurns), Potency: config.Potency,
		DurationMS: config.DurationMS, IntervalMS: config.IntervalMS,
		Modifier: AttributeModifier{AttackFlat: modifiers[1], DefenseFlat: modifiers[2], SpeedFlat: modifiers[3]},
	}
	if err := status.Validate(); err != nil {
		return StatusConfig{}, err
	}
	return status, nil
}

// addEquippedSkills 仅从游戏服确认的已穿戴装备读取法宝主动技能。
func (c *Compiler) addEquippedSkills(unit *UnitConfig, role *pb.Role) error {
	seen := map[string]bool{unit.Skills.Basic().ID: true}
	for _, skill := range unit.Skills.Active() {
		seen[skill.ID] = true
	}
	active := unit.Skills.Active()
	for _, equipped := range role.GetEquips() {
		equip := glconf.GetBattleEquipCfg(equipped.GetEquipConfigId())
		if equip == nil {
			return fmt.Errorf("缺少装备配置 %d", equipped.GetEquipConfigId())
		}
		display := glconf.GetItemCfgNoErr(equip.GetCfgID())
		item := &pb.BattleCarriedItem{ConfigId: equip.GetCfgID(), Name: display.GetName(), IconKey: display.GetIconKey()}
		unit.CarriedItems = append(unit.CarriedItems, item)
		id := equip.GetActiveSkillID()
		if id == 0 {
			continue
		}
		skill, err := c.commandSkill(id, "active")
		if err != nil {
			return err
		}
		item.SkillId = skill.ID
		if !seen[skill.ID] {
			active = append(active, skill)
			seen[skill.ID] = true
		}
	}
	if len(active) > len(unit.Skills.Active()) {
		unit.Skills = unit.Skills.WithActive(active)
	}
	return nil
}

// configureMonsterAI 校验配置的每一步均属于怪物自身技能。
func configureMonsterAI(monsterID int32, unit *UnitConfig) error {
	cfg := glconf.GetBattleMonsterCfg(monsterID)
	if cfg == nil {
		return fmt.Errorf("缺少怪物配置 %d", monsterID)
	}
	if cfg.AIFirstDelayMS < 0 {
		return fmt.Errorf("怪物 %d 的首次出手延迟不能为负数", monsterID)
	}
	allowed := map[string]bool{unit.Skills.Basic().ID: true}
	for _, skill := range unit.Skills.Active() {
		allowed[skill.ID] = true
	}
	var sequence []string
	for _, id := range cfg.AISkillSequence {
		skill := strconv.FormatInt(int64(id), 10)
		if !allowed[skill] {
			return fmt.Errorf("怪物 %d 的出招序列包含未携带技能 %d", monsterID, id)
		}
		sequence = append(sequence, skill)
	}
	rules, err := strategy.Compile(cfg.AICastRules, allowed)
	if err != nil {
		return fmt.Errorf("怪物 %d: %w", monsterID, err)
	}
	unit.CastRules = rules
	unit.RobotSequence = sequence
	unit.RobotFirstDelay = int64(cfg.AIFirstDelayMS)
	return nil
}

// BuildJoinedRole 从 Game 的角色快照编译增援单位，使用与开场相同的装备技能规则。
func (c *Compiler) BuildJoinedRole(role *pb.Role) (UnitConfig, error) {
	u, err := c.buildRoleUnit(role, pb.BattleTeam_BATTLE_TEAM_ATTACKER)
	if err == nil {
		err = c.addEquippedSkills(&u, role)
	}
	return u, err
}

// RoleAttributes contains compiled battle attributes.
//
//go:generate accessor-gen
type RoleAttributes struct {
	MaxHP           int64           // Maximum health.
	Attack          int64           // Attack power.
	Defense         int64           // Defense.
	Speed           int64           // Action speed.
	DamageModifiers DamageModifiers // 战斗中根据伤害来源和目标结算的千分比属性。
}

// RoleStatCalculator 在编译时按角色快照计算一次参战属性。
type RoleStatCalculator interface {
	Calculate(*pb.Role, *glconf.BattleRoleCfg, []*glconf.BattleEquipCfg) (RoleAttributes, error)
}

type configuredRoleStatCalculator struct{}

// CalculateRoleAttributes 根据角色及装备数据计算参战属性。
func (c *Compiler) CalculateRoleAttributes(role *pb.Role) (RoleAttributes, error) {
	if c == nil {
		return RoleAttributes{}, fmt.Errorf("battle config compiler is not initialized")
	}
	if role == nil {
		return RoleAttributes{}, fmt.Errorf("role is required")
	}
	config := glconf.GetBattleRoleCfg(role.GetRoleConfigId())
	if config == nil {
		return RoleAttributes{}, fmt.Errorf("role battle config not found: role_config_id=%d", role.GetRoleConfigId())
	}
	return c.applyRoleEquips(role, config)
}

// Calculate 按游戏服汇总的属性词条计算角色属性：先叠加全部固定值，再按全部千分比之和放大。
// 装备属性已由游戏服计入 Role.Buffs，equips 只用于校验装备配置存在，不再重复叠加。
func (configuredRoleStatCalculator) Calculate(roleState *pb.Role, role *glconf.BattleRoleCfg, _ []*glconf.BattleEquipCfg) (RoleAttributes, error) {
	base := [attributeCount]int64{role.MaxHP, role.Attack, role.Defense, role.Speed}
	return applyBuffs(base, roleState.GetBuffs())
}

// attributeCount 是具有基础值的属性数量，依次为生命、攻击、防御、速度。
const attributeCount = 4

// applyBuffs 在基础属性上叠加属性词条，词条编号不存在、数值为负或计算溢出时返回错误。
func applyBuffs(base [attributeCount]int64, buffs []*common.BuffValue) (RoleAttributes, error) {
	flat, permille := base, [glconf.BuffAttrBossDamage]int64{}
	var buffBonus map[int32]int64
	for _, b := range buffs {
		config := glconf.GetBuffCfgNoErr(b.GetBuffId())
		if config == nil {
			return RoleAttributes{}, fmt.Errorf("unknown buff id=%d", b.GetBuffId())
		}
		value := b.GetValue()
		if value < 0 {
			return RoleAttributes{}, fmt.Errorf("buff id=%d has negative value %d", b.GetBuffId(), value)
		}
		if targetID := config.GetTargetBuffID(); targetID > 0 {
			if config.GetValueType() != glconf.BuffValuePermille {
				return RoleAttributes{}, fmt.Errorf("buff id=%d requires a permille value", b.GetBuffId())
			}
			if buffBonus == nil {
				buffBonus = make(map[int32]int64)
			}
			if buffBonus[targetID] > math.MaxInt64-value {
				return RoleAttributes{}, fmt.Errorf("buff id=%d overflows modifier", b.GetBuffId())
			}
			buffBonus[targetID] += value
			continue
		}
		index := int(config.GetAttr()) - 1
		if index < 0 || index >= len(permille) {
			return RoleAttributes{}, fmt.Errorf("unknown buff id=%d", b.GetBuffId())
		}
		switch config.GetValueType() {
		case glconf.BuffValueFlat:
			if index >= attributeCount {
				return RoleAttributes{}, fmt.Errorf("buff id=%d requires a permille value", b.GetBuffId())
			}
			if flat[index] > math.MaxInt64-value {
				return RoleAttributes{}, fmt.Errorf("buff id=%d overflows attribute", b.GetBuffId())
			}
			flat[index] += value
		case glconf.BuffValuePermille:
			if permille[index] > math.MaxInt64-value {
				return RoleAttributes{}, fmt.Errorf("buff id=%d overflows modifier", b.GetBuffId())
			}
			permille[index] += value
		default:
			return RoleAttributes{}, fmt.Errorf("buff id=%d has invalid value type %d", b.GetBuffId(), config.GetValueType())
		}
	}
	var result [attributeCount]int64
	for index := range result {
		value, err := scalePermille(flat[index], permille[index])
		if err != nil {
			return RoleAttributes{}, err
		}
		result[index] = value
	}
	modifiers := DamageModifiers{
		Lifesteal: permille[glconf.BuffAttrLifesteal-1],
		Boss:      permille[glconf.BuffAttrBossDamage-1],
		BuffBonus: buffBonus,
	}
	if !modifiers.Valid() {
		return RoleAttributes{}, fmt.Errorf("damage modifier out of range")
	}
	return RoleAttributes{MaxHP: result[0], Attack: result[1], Defense: result[2], Speed: result[3], DamageModifiers: modifiers}, nil
}

// scalePermille 按千分比放大属性并检查数值范围，结果为 base × (1000 + permille) / 1000。
func scalePermille(base, permille int64) (int64, error) {
	if permille < 0 || permille > math.MaxInt64-1000 {
		return 0, fmt.Errorf("permille modifier out of range: %d", permille)
	}
	factor := 1000 + permille
	if base < 0 || base > math.MaxInt64/factor {
		return 0, fmt.Errorf("battle attribute out of range: %d", base)
	}
	return base * factor / 1000, nil
}

// BuildGrantRole 在私有角色副本上叠加装备或天赋的属性词条，复用开场的属性和技能编译流程。
func (c *Compiler) BuildGrantRole(role *pb.Role, grant *pb.BattleGrant) (*pb.Role, UnitConfig, error) {
	var empty UnitConfig
	if role == nil {
		return nil, empty, fmt.Errorf("缺少角色入场快照")
	}
	next := proto.Clone(role).(*pb.Role)
	switch grant.GetEffect().(type) {
	case *pb.BattleGrant_EquipConfigId:
		equip := glconf.GetBattleEquipCfgNoErr(grant.GetEquipConfigId())
		if equip == nil {
			return nil, empty, fmt.Errorf("缺少装备配置 %d", grant.GetEquipConfigId())
		}
		next.Equips = append(next.GetEquips(), &pb.RoleEquip{EquipId: grant.GetGrantId(), EquipConfigId: grant.GetEquipConfigId()})
		next.Buffs = addBuffs(next.GetBuffs(), glconf.GetBattleEquipBuffs(equip))
	case *pb.BattleGrant_TalentNodeId:
		cfg := glconf.GetTalentNodeCfgNoErr(grant.GetTalentNodeId())
		if cfg == nil {
			return nil, empty, fmt.Errorf("缺少天赋节点 %d", grant.GetTalentNodeId())
		}
		next.Buffs = addBuffs(next.GetBuffs(), glconf.ConfigBuffs(cfg.GetBuffs()))
	default:
		return nil, empty, fmt.Errorf("未知角色增益")
	}
	compiled, err := c.BuildJoinedRole(next)
	return next, compiled, err
}

// BuildGrantStatus 通过战斗状态表解析玩法发放的状态。
func (c *Compiler) BuildGrantStatus(id int32) (StatusConfig, error) { return c.buildStatus(id) }

// addBuffs 把新增词条合并到角色已有的属性词条列表，返回按编号升序的新列表，数值溢出由属性计算拒绝。
func addBuffs(current []*common.BuffValue, extra map[int32]int64) []*common.BuffValue {
	totals := make(map[int32]int64, len(current)+len(extra))
	for _, buff := range current {
		totals[buff.GetBuffId()] += buff.GetValue()
	}
	for id, value := range extra {
		if value > 0 && totals[id] > math.MaxInt64-value {
			totals[id] = math.MaxInt64
			continue
		}
		totals[id] += value
	}
	ids := make([]int32, 0, len(totals))
	for id := range totals {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	result := make([]*common.BuffValue, 0, len(ids))
	for _, id := range ids {
		result = append(result, &common.BuffValue{BuffId: id, Value: totals[id]})
	}
	return result
}
