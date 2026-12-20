package engine

import (
	"math"

	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
)

// DamageModifiers 是角色伤害结算时使用的千分比属性，按同属性合计。
type DamageModifiers struct {
	Lifesteal int64
	Boss      int64
	IceBurst  int64
	Thunder   int64
}

// Valid 校验属性非负，并保证首领和任一核心增伤相加后不会溢出。
func (m DamageModifiers) Valid() bool {
	return m.Lifesteal >= 0 && m.Boss >= 0 && m.IceBurst >= 0 && m.Thunder >= 0 &&
		max(m.IceBurst, m.Thunder) <= math.MaxInt64-1000-m.Boss
}

// damageAgainst 在护盾吸收前叠加对敌增伤，仅积攒核心本身享受冰爆或天雷加成。
func (actor *unit) damageAgainst(target *unit, amount int64, charge pb.EffectType) int64 {
	if amount <= 0 || actor.Config.Team == target.Config.Team {
		return amount
	}
	m := actor.Config.DamageModifiers
	var bonus int64
	if target.Config.Boss {
		bonus = m.Boss
	}
	switch charge {
	case pb.EffectType_EFFECT_TYPE_ICE_BURST:
		bonus += m.IceBurst
	case pb.EffectType_EFFECT_TYPE_THUNDER:
		bonus += m.Thunder
	}
	if bonus == 0 {
		return amount
	}
	return jadeScale(amount, 1000+bonus)
}

// RollDamage 对效果算出的伤害依次执行浮动、暴击和保底，保持战斗随机数的消耗顺序。
func (context EffectContext) RollDamage(amount int64) (int64, bool) {
	rules, rng := context.Rules, context.RNG
	if variance := rules.DamageVariancePermille; variance > 0 {
		span := variance*2 + 1
		offset := int64(rng.Uint64()%uint64(span)) - variance
		amount = amount * (1000 + offset) / 1000
	}
	critical := rules.CritChancePermille > 0 && rng.Permille() < rules.CritChancePermille
	if critical {
		amount = amount * rules.CritMultiplierPermille / 1000
	}
	return max(1, amount), critical
}

// ApplyDamage 扣除目标生命值并写入伤害事件。
func ApplyDamage(context EffectApplyContext, resolution EffectResolution) error {
	before := context.Target.HP()
	amount := resolution.Amount
	if amount > before {
		amount = before
	}
	if amount < 0 {
		amount = 0
	}
	context.Target.SetHP(before - amount)
	context.Emit(
		pb.BattleEventType_BATTLE_EVENT_TYPE_DAMAGE, "", amount,
		before, context.Target.HP(), resolution,
	)
	return nil
}
