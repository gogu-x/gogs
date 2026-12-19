package engine

import pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"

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
