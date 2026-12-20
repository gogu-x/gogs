package battleconfig

import (
	"fmt"
	"math"

	"github.com/gogu-x/gogs/battle/battle/internal/engine"
	"github.com/gogu-x/gogs/glconf"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
	common "github.com/gogu-x/gogs/pb/cspb/pb_common"
)

// RoleAttributes contains compiled battle attributes.
//
//go:generate accessor-gen
type RoleAttributes struct {
	MaxHP           int64                  // Maximum health.
	Attack          int64                  // Attack power.
	Defense         int64                  // Defense.
	Speed           int64                  // Action speed.
	DamageModifiers engine.DamageModifiers // 战斗中根据伤害来源和目标结算的千分比属性。
}

// RoleStatCalculator 在编译时按角色快照计算一次参战属性。
type RoleStatCalculator interface {
	Calculate(*pb.Role, *glconf.BattleRoleCfg, []*glconf.BattleEquipCfg) (RoleAttributes, error)
}

type RoleSkillProgression interface {
	Apply(*pb.RoleSkill, engine.SkillConfig) (engine.SkillConfig, error)
}

type configuredRoleSkillProgression struct{}

// Apply 保留配置中编译好的技能属性。
func (configuredRoleSkillProgression) Apply(_ *pb.RoleSkill, skill engine.SkillConfig) (engine.SkillConfig, error) {
	return skill, nil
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
	flat, permille := base, [glconf.BuffAttrThunderDamage]int64{}
	for _, buff := range buffs {
		config := glconf.GetBuffCfgNoErr(buff.GetBuffId())
		index := int(config.GetAttr()) - 1
		if config == nil || index < 0 || index >= len(permille) {
			return RoleAttributes{}, fmt.Errorf("unknown buff id=%d", buff.GetBuffId())
		}
		value := buff.GetValue()
		if value < 0 {
			return RoleAttributes{}, fmt.Errorf("buff id=%d has negative value %d", buff.GetBuffId(), value)
		}
		switch config.GetValueType() {
		case glconf.BuffValueFlat:
			if index >= attributeCount {
				return RoleAttributes{}, fmt.Errorf("buff id=%d requires a permille value", buff.GetBuffId())
			}
			if flat[index] > math.MaxInt64-value {
				return RoleAttributes{}, fmt.Errorf("buff id=%d overflows attribute", buff.GetBuffId())
			}
			flat[index] += value
		case glconf.BuffValuePermille:
			if permille[index] > math.MaxInt64-value {
				return RoleAttributes{}, fmt.Errorf("buff id=%d overflows modifier", buff.GetBuffId())
			}
			permille[index] += value
		default:
			return RoleAttributes{}, fmt.Errorf("buff id=%d has invalid value type %d", buff.GetBuffId(), config.GetValueType())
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
	modifiers := engine.DamageModifiers{
		Lifesteal: permille[glconf.BuffAttrLifesteal-1],
		Boss:      permille[glconf.BuffAttrBossDamage-1],
		IceBurst:  permille[glconf.BuffAttrIceDamage-1],
		Thunder:   permille[glconf.BuffAttrThunderDamage-1],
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
