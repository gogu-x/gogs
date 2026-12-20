package glconf

import "github.com/gogu-x/gogs/pb/cspb/pb_common"

// BuffCfg.value_type 取值。
const (
	BuffValueFlat     = 1 // 固定值，直接加到属性上。
	BuffValuePermille = 2 // 千分比，按 (1 + 千分比/1000) 放大属性。
)

// BuffCfg.attr 中的战斗加成与魂玉局部属性。
const (
	BuffAttrLifesteal     = 5
	BuffAttrBossDamage    = 6
	BuffAttrIceDamage     = 7
	BuffAttrThunderDamage = 8
	BuffAttrHedao         = 9
	SoulJadeHedaoID       = BuffAttrHedao*100 + BuffValuePermille
)

// buffModifierType 是配置中属性词条使用的 TypIDVal.typ 取值。
const buffModifierType = "buff"

// ValidBuff 判断属性词条编号存在且数值类型合法。
func ValidBuff(id int32) bool {
	buff := GetBuffCfgNoErr(id)
	return buff != nil && buff.GetAttr() > 0 && (buff.GetValueType() == BuffValueFlat || buff.GetValueType() == BuffValuePermille)
}

// ValidPermilleBuff 判断属性词条编号存在且为千分比类型，魂玉词条只允许千分比。
func ValidPermilleBuff(id int32) bool {
	return ValidBuff(id) && GetBuffCfgNoErr(id).GetValueType() == BuffValuePermille
}

// RangeConfigBuffs 逐条读取配置中的属性加成，便于多个天赋节点直接累加到同一份结果。
func RangeConfigBuffs(modifiers []*pb_common.TypIDVal, add func(int32, int64)) {
	for _, modifier := range modifiers {
		if modifier.GetTyp() == buffModifierType {
			add(modifier.GetId(), modifier.GetVal())
		}
	}
}

// ConfigBuffs 把配置中的属性词条列表按编号汇总，忽略非属性词条的条目，返回的 map 由调用方持有。
func ConfigBuffs(modifiers []*pb_common.TypIDVal) map[int32]int64 {
	result := make(map[int32]int64, len(modifiers))
	RangeConfigBuffs(modifiers, func(id int32, value int64) {
		result[id] += value
	})
	return result
}

// validConfigBuffs 判断配置中的属性词条全部为已配置编号且数值不为负。
func validConfigBuffs(modifiers []*pb_common.TypIDVal) bool {
	for _, modifier := range modifiers {
		if modifier.GetTyp() != buffModifierType || !ValidBuff(modifier.GetId()) || modifier.GetVal() < 0 {
			return false
		}
	}
	return true
}
