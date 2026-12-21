package attribute

import (
	"fmt"

	"github.com/gogu-x/gogs/battle/battle/internal/skill"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
)

func checkFlag(cfg *skill.ActionConfig, name skill.ParamKey) error {
	v := cfg.Optional(name, 0)
	if v < 0 || v > 1 {
		return fmt.Errorf("标志参数 %s 只能为 0 或 1", name)
	}
	return nil
}

func checkSingle(cfg *skill.ActionConfig) error {
	if err := cfg.Allow([]skill.ParamKey{skill.ParamValue, skill.ParamDurationMS}, []skill.ParamKey{skill.ParamEmitBefore, skill.ParamEmitAfter}); err != nil {
		return err
	}
	if cfg.Param(skill.ParamValue) == 0 || cfg.Param(skill.ParamDurationMS) <= 0 {
		return fmt.Errorf("属性增减值不能为零，持续时间须为正")
	}
	if err := checkFlag(cfg, skill.ParamEmitBefore); err != nil {
		return err
	}
	return checkFlag(cfg, skill.ParamEmitAfter)
}

// Attack 限时增减目标攻击力，value 为负时降低。
type Attack struct{}

// Check 校验攻击增减的参数。
func (Attack) Check(_ skill.EventType, _ pb.TargetRule, cfg *skill.ActionConfig) error {
	return checkSingle(cfg)
}

// Apply 为目标附加攻击增减，按配置支持前后联动。
func (Attack) Apply(c skill.Context, target skill.Unit) {
	cfg := c.ActionCfg()
	val, dur := cfg.Param(skill.ParamValue), cfg.Param(skill.ParamDurationMS)
	emitBefore, emitAfter := cfg.Optional(skill.ParamEmitBefore, 0) == 1, cfg.Optional(skill.ParamEmitAfter, 0) == 1
	var enhanced int32
	if emitBefore || emitAfter {
		c.SetAmount(val)
		c.SetDuration(dur)
		if emitBefore {
			enhanced = c.Emit(skill.EventBeforeEffect)
			val, dur = c.GetAmount(), c.GetDuration()
		}
	}
	c.Buff(target, dur, skill.AttributeModifier{AttackFlat: val})
	if enhanced != 0 && target != nil && target.Alive() {
		c.NoticeAs(target, enhanced)
	}
	if emitAfter {
		c.Emit(skill.EventAfterEffect)
	}
}

// Defense 限时增减目标防御力，value 为负时降低。
type Defense struct{}

// Check 校验防御增减的参数。
func (Defense) Check(_ skill.EventType, _ pb.TargetRule, cfg *skill.ActionConfig) error {
	return checkSingle(cfg)
}

// Apply 为目标附加防御增减，按配置支持前后联动。
func (Defense) Apply(c skill.Context, target skill.Unit) {
	cfg := c.ActionCfg()
	val, dur := cfg.Param(skill.ParamValue), cfg.Param(skill.ParamDurationMS)
	emitBefore, emitAfter := cfg.Optional(skill.ParamEmitBefore, 0) == 1, cfg.Optional(skill.ParamEmitAfter, 0) == 1
	var enhanced int32
	if emitBefore || emitAfter {
		c.SetAmount(val)
		c.SetDuration(dur)
		if emitBefore {
			enhanced = c.Emit(skill.EventBeforeEffect)
			val, dur = c.GetAmount(), c.GetDuration()
		}
	}
	c.Buff(target, dur, skill.AttributeModifier{DefenseFlat: val})
	if enhanced != 0 && target != nil && target.Alive() {
		c.NoticeAs(target, enhanced)
	}
	if emitAfter {
		c.Emit(skill.EventAfterEffect)
	}
}

// Speed 限时增减目标速度，value 为负时降低；可选目标为自身时改用 self_value、先解控及前后联动。
type Speed struct{}

// Check 校验速度增减的参数。
func (Speed) Check(_ skill.EventType, _ pb.TargetRule, cfg *skill.ActionConfig) error {
	if err := cfg.Allow([]skill.ParamKey{skill.ParamValue, skill.ParamDurationMS}, []skill.ParamKey{skill.ParamSelfValue, skill.ParamRemoveControl, skill.ParamEmitBefore, skill.ParamEmitAfter}); err != nil {
		return err
	}
	if cfg.Param(skill.ParamValue) == 0 || cfg.Param(skill.ParamDurationMS) <= 0 {
		return fmt.Errorf("速度增减值不能为零，持续时间须为正")
	}
	if cfg.Has(skill.ParamSelfValue) && cfg.Param(skill.ParamSelfValue) == 0 {
		return fmt.Errorf("自身速度增减值不能为零")
	}
	for _, flag := range []skill.ParamKey{skill.ParamRemoveControl, skill.ParamEmitBefore, skill.ParamEmitAfter} {
		if err := checkFlag(cfg, flag); err != nil {
			return err
		}
	}
	return nil
}

// Apply 为目标附加速度增减，按需先移除本次控制并触发前后联动。
func (Speed) Apply(c skill.Context, target skill.Unit) {
	cfg := c.ActionCfg()
	if cfg.Optional(skill.ParamRemoveControl, 0) == 1 {
		c.RemoveControl()
	}
	val, dur := cfg.Param(skill.ParamValue), cfg.Param(skill.ParamDurationMS)
	if cfg.Has(skill.ParamSelfValue) && target == c.OwnerUnit() {
		val = cfg.Param(skill.ParamSelfValue)
	}
	emitBefore, emitAfter := cfg.Optional(skill.ParamEmitBefore, 0) == 1, cfg.Optional(skill.ParamEmitAfter, 0) == 1
	var enhanced int32
	if emitBefore || emitAfter {
		c.SetAmount(val)
		c.SetDuration(dur)
		if emitBefore {
			enhanced = c.Emit(skill.EventBeforeEffect)
			val, dur = c.GetAmount(), c.GetDuration()
		}
	}
	c.Buff(target, dur, skill.AttributeModifier{SpeedFlat: val})
	if enhanced != 0 && target != nil && target.Alive() {
		c.NoticeAs(target, enhanced)
	}
	if emitAfter {
		c.Emit(skill.EventAfterEffect)
	}
}

// MultiAttr 为持有者施加同源复合属性增益，保留当前上下文目标供后置联动读取。
type MultiAttr struct{}

// SelfTargeted 声明该动作作用于持有者并保留原上下文目标。
func (MultiAttr) SelfTargeted() bool { return true }

// Check 校验复合属性增益参数。
func (MultiAttr) Check(_ skill.EventType, _ pb.TargetRule, cfg *skill.ActionConfig) error {
	if err := cfg.Allow([]skill.ParamKey{skill.ParamDurationMS}, []skill.ParamKey{skill.ParamAttack, skill.ParamDefense, skill.ParamSpeed, skill.ParamEmitAfter}); err != nil {
		return err
	}
	if cfg.Param(skill.ParamDurationMS) <= 0 {
		return fmt.Errorf("持续时间须为正")
	}
	if cfg.Optional(skill.ParamAttack, 0) == 0 && cfg.Optional(skill.ParamDefense, 0) == 0 && cfg.Optional(skill.ParamSpeed, 0) == 0 {
		return fmt.Errorf("复合属性增益至少需配置一项非零属性")
	}
	return checkFlag(cfg, skill.ParamEmitAfter)
}

// Apply 为持有者施加复合属性增益并按需派发 EventAfterEffect。
func (MultiAttr) Apply(c skill.Context, _ skill.Unit) {
	cfg := c.ActionCfg()
	dur := cfg.Param(skill.ParamDurationMS)
	c.SetDuration(dur)
	c.Buff(c.OwnerUnit(), dur, skill.AttributeModifier{
		AttackFlat:  cfg.Optional(skill.ParamAttack, 0),
		DefenseFlat: cfg.Optional(skill.ParamDefense, 0),
		SpeedFlat:   cfg.Optional(skill.ParamSpeed, 0),
	})
	if cfg.Optional(skill.ParamEmitAfter, 0) == 1 {
		c.Emit(skill.EventAfterEffect)
	}
}

// SpreadDefenseDebuff 将来源减防按站位扩散给其他敌人。
type SpreadDefenseDebuff struct{}

// SelfTargeted 声明该动作自行按站位选取除主目标外的敌人。
func (SpreadDefenseDebuff) SelfTargeted() bool { return true }

// Check 校验减防扩散的时机与参数。
func (SpreadDefenseDebuff) Check(timing skill.EventType, _ pb.TargetRule, cfg *skill.ActionConfig) error {
	if timing != skill.EventAfterEffect {
		return fmt.Errorf("扩散减防仅支持挂接后置联动时机")
	}
	if err := cfg.Allow([]skill.ParamKey{skill.ParamTargets}, []skill.ParamKey{skill.ParamExtraChance}); err != nil {
		return err
	}
	if cfg.Param(skill.ParamTargets) <= 0 {
		return fmt.Errorf("扩散目标数须为正")
	}
	if chance := cfg.Optional(skill.ParamExtraChance, 0); chance < 0 || chance > 1000 {
		return fmt.Errorf("额外目标概率须在 0 至 1000 之间")
	}
	return nil
}

// Apply 对除当前目标外的限定数量敌人施加同源减防。
func (SpreadDefenseDebuff) Apply(c skill.Context, _ skill.Unit) {
	cfg := c.ActionCfg()
	limit := cfg.Param(skill.ParamTargets) + c.ExtraChance(int32(cfg.Optional(skill.ParamExtraChance, 0)))
	mod := skill.AttributeModifier{DefenseFlat: c.GetAmount()}
	for i, enemy := range c.Enemies(c.TargetUnit(), false) {
		if int64(i) >= limit {
			break
		}
		c.BuffAs(enemy, c.GetSourceID(), c.GetDuration(), mod)
		c.Notice(enemy)
	}
}
