// Package heal 提供统一的单体治疗、群体治疗与持续治疗（HOT）动作。
package heal

import (
	"fmt"

	"github.com/gogu-x/gogs/battle/battle/internal/skill"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
)

const (
	targetCurrent         int64 = 0 // 沿用当前目标。
	targetLowestAlly      int64 = 1 // 生命比例最低的存活友方。
	targetOtherLowestAlly int64 = 2 // 除当前目标外生命比例最低的受伤友方。
	targetOwner           int64 = 3 // 持有者自身。
	targetActor           int64 = 4 // 事件发起者。
)

const (
	basisAttack      int64 = 0 // 持有者攻击力。
	basisOwnerMaxHP  int64 = 1 // 持有者最大生命。
	basisEventAmount int64 = 2 // 上游事件结算值。
)

const (
	afterNone       int64 = 0
	afterUsesAttack int64 = 1 // AfterEffect 前把治疗前攻击力写入 Amount。
	afterUsesActual int64 = 2 // AfterEffect 前把实际回血量写入 Amount。
)

// Direct 实现参数化的直接治疗动作，统一覆盖各类单体治疗被动。
type Direct struct{}

// SelfTargeted 声明该动作按 target_mode 自行选取目标并按需更新当前目标。
func (Direct) SelfTargeted() bool { return true }

// Check 校验单体治疗的必填与可选参数。
func (Direct) Check(_ skill.EventType, _ pb.TargetRule, cfg *skill.ActionConfig) error {
	if err := cfg.Allow(
		[]skill.ParamKey{skill.ParamRatio},
		[]skill.ParamKey{skill.ParamBasis, skill.ParamTargetMode, skill.ParamDirect, skill.ParamEmitBefore, skill.ParamBeforeCoeff, skill.ParamEmitAfter, skill.ParamAfterMode, skill.ParamEmitOverflow, skill.ParamApplyOnHealed, skill.ParamHPCap, skill.ParamSameRatio},
	); err != nil {
		return err
	}
	if cfg.Param(skill.ParamRatio) <= 0 {
		return fmt.Errorf("治疗比例 ratio 须为正")
	}
	if basis := cfg.Optional(skill.ParamBasis, basisAttack); basis < basisAttack || basis > basisEventAmount {
		return fmt.Errorf("治疗基数 basis 只能为 0、1 或 2")
	}
	if mode := cfg.Optional(skill.ParamTargetMode, targetCurrent); mode < targetCurrent || mode > targetActor {
		return fmt.Errorf("治疗目标模式 target_mode 只能为 0 至 4")
	}
	if afterMode := cfg.Optional(skill.ParamAfterMode, afterNone); afterMode < afterNone || afterMode > afterUsesActual {
		return fmt.Errorf("后置写入模式 after_mode 只能为 0、1 或 2")
	}
	for _, flag := range []skill.ParamKey{skill.ParamDirect, skill.ParamEmitBefore, skill.ParamBeforeCoeff, skill.ParamEmitAfter, skill.ParamEmitOverflow, skill.ParamApplyOnHealed} {
		if v := cfg.Optional(flag, 0); v < 0 || v > 1 {
			return fmt.Errorf("标志参数 %s 只能为 0 或 1", flag)
		}
	}
	if cfg.Has(skill.ParamHPCap) && cfg.Param(skill.ParamHPCap) <= 0 {
		return fmt.Errorf("最大生命上限系数 hp_cap 须为正")
	}
	if cfg.Has(skill.ParamSameRatio) && cfg.Param(skill.ParamSameRatio) <= 0 {
		return fmt.Errorf("同目标比例 same_ratio 须为正")
	}
	return nil
}

// Apply 按配置选取目标、计算治疗量、执行治疗并按需派发联动。
func (Direct) Apply(c skill.Context, _ skill.Unit) {
	cfg := c.ActionCfg()
	targetMode := cfg.Optional(skill.ParamTargetMode, targetCurrent)
	target := pickTarget(c, targetMode)
	if target == nil || !target.Alive() {
		return
	}
	if targetMode == targetOtherLowestAlly && target.HP() >= target.MaxHP() {
		return
	}
	if targetMode == targetLowestAlly {
		c.SetTargetUnit(target)
	}

	ratio := cfg.Param(skill.ParamRatio)
	if cfg.Has(skill.ParamSameRatio) && c.ActorUnit() == c.TargetUnit() {
		ratio = cfg.Param(skill.ParamSameRatio)
	}

	afterMode := cfg.Optional(skill.ParamAfterMode, afterNone)
	var attackBefore int64
	if afterMode == afterUsesAttack {
		attackBefore = c.AttackPower()
	}

	emitBefore := cfg.Optional(skill.ParamEmitBefore, 0) == 1
	beforeCoeff := cfg.Optional(skill.ParamBeforeCoeff, 0) == 1
	var enhanced int32
	var raw int64
	if emitBefore && beforeCoeff {
		c.SetAmount(ratio)
		enhanced = c.Emit(skill.EventBeforeEffect)
		raw = skill.ScalePermille(c.AttackPower(), c.GetAmount())
	} else {
		raw = calcAmount(c, cfg, ratio, attackBefore)
		if emitBefore {
			c.SetAmount(raw)
			enhanced = c.Emit(skill.EventBeforeEffect)
			raw = c.GetAmount()
		}
	}

	emitOverflow := cfg.Optional(skill.ParamEmitOverflow, 0) == 1
	var adjusted int64
	if emitOverflow {
		adjusted = c.HealingAmount(target, raw)
	}
	actual := c.Heal(target, raw, cfg.Optional(skill.ParamDirect, 0) == 1)
	if cfg.Optional(skill.ParamApplyOnHealed, 0) == 1 && actual > 0 {
		c.SetApplied(true)
	}
	if enhanced != 0 {
		if !beforeCoeff || c.GetAmount() != ratio {
			c.NoticeAs(target, enhanced)
		}
	}
	if afterMode == afterUsesAttack {
		c.SetAmount(attackBefore)
	} else if afterMode == afterUsesActual {
		c.SetAmount(actual)
	}
	if cfg.Optional(skill.ParamEmitAfter, 0) == 1 {
		c.Emit(skill.EventAfterEffect)
	}
	if emitOverflow {
		c.SetAmount(adjusted - actual)
		c.Emit(skill.EventHealOverflow)
	}
}

func pickTarget(c skill.Context, mode int64) skill.Unit {
	switch mode {
	case targetLowestAlly:
		return c.Lowest(nil)
	case targetOtherLowestAlly:
		return c.Lowest(c.TargetUnit())
	case targetOwner:
		return c.OwnerUnit()
	case targetActor:
		return c.ActorUnit()
	default:
		return c.TargetUnit()
	}
}

func calcAmount(c skill.Context, cfg *skill.ActionConfig, ratio, attackBefore int64) int64 {
	var base int64
	switch cfg.Optional(skill.ParamBasis, basisAttack) {
	case basisOwnerMaxHP:
		base = c.OwnerUnit().MaxHP()
	case basisEventAmount:
		base = c.GetAmount()
	default:
		if attackBefore > 0 {
			base = attackBefore
		} else {
			base = c.AttackPower()
		}
	}
	amount := skill.ScalePermille(base, ratio)
	if hpCap := cfg.Optional(skill.ParamHPCap, 0); hpCap > 0 {
		limit := skill.ScalePermille(c.OwnerUnit().MaxHP(), hpCap)
		amount = min(amount, limit)
	}
	return amount
}

// Group 实现参数化的群体治疗动作（受伤友方群疗或施法配对双人治疗）。
type Group struct{}

// SelfTargeted 声明该动作自行收集全部群疗目标并统一结算联动。
func (Group) SelfTargeted() bool { return true }

// Check 校验群疗参数。
func (Group) Check(_ skill.EventType, _ pb.TargetRule, cfg *skill.ActionConfig) error {
	if err := cfg.Allow([]skill.ParamKey{skill.ParamRatio}, []skill.ParamKey{skill.ParamTargets, skill.ParamPaired, skill.ParamApplyOnHealed, skill.ParamEmitAfterEach}); err != nil {
		return err
	}
	if cfg.Param(skill.ParamRatio) <= 0 {
		return fmt.Errorf("群疗系数 ratio 须为正")
	}
	for _, flag := range []skill.ParamKey{skill.ParamPaired, skill.ParamApplyOnHealed, skill.ParamEmitAfterEach} {
		if v := cfg.Optional(flag, 0); v < 0 || v > 1 {
			return fmt.Errorf("标志参数 %s 只能为 0 或 1", flag)
		}
	}
	paired := cfg.Optional(skill.ParamPaired, 0) == 1
	if paired {
		if cfg.Has(skill.ParamTargets) {
			return fmt.Errorf("配对群疗不能同时配置 targets")
		}
	} else if !cfg.Has(skill.ParamTargets) || cfg.Param(skill.ParamTargets) <= 0 {
		return fmt.Errorf("受伤友方群疗需配置正数 targets")
	}
	return nil
}

// Apply 选取目标列表执行群体治疗并按需派发后续联动。
func (Group) Apply(c skill.Context, _ skill.Unit) {
	cfg := c.ActionCfg()
	amount := skill.ScalePermille(c.AttackPower(), cfg.Param(skill.ParamRatio))
	if cfg.Optional(skill.ParamPaired, 0) == 1 {
		targets := []skill.Unit{c.ActorUnit()}
		if c.TargetUnit() != c.ActorUnit() {
			targets = append(targets, c.TargetUnit())
		}
		c.GroupHeal(targets, amount)
		if cfg.Optional(skill.ParamEmitAfterEach, 0) == 1 {
			for _, target := range targets {
				c.SetTargetUnit(target)
				c.Emit(skill.EventAfterEffect)
			}
		}
		return
	}
	if c.GroupHeal(c.Injured(cfg.Param(skill.ParamTargets)), amount) && cfg.Optional(skill.ParamApplyOnHealed, 0) == 1 {
		c.SetApplied(true)
	}
}

// HOT 实现参数化的持续治疗动作。
type HOT struct{}

// SelfTargeted 声明该动作按配置作用于自身或受伤友方列表。
func (HOT) SelfTargeted() bool { return true }

// Check 校验持续治疗参数。
func (HOT) Check(_ skill.EventType, _ pb.TargetRule, cfg *skill.ActionConfig) error {
	if err := cfg.Allow([]skill.ParamKey{skill.ParamTickRatio, skill.ParamSeconds}, []skill.ParamKey{skill.ParamTargets, skill.ParamBasis}); err != nil {
		return err
	}
	if cfg.Param(skill.ParamTickRatio) <= 0 || cfg.Param(skill.ParamSeconds) <= 0 {
		return fmt.Errorf("持续治疗每跳系数和秒数须为正")
	}
	if cfg.Has(skill.ParamTargets) && cfg.Param(skill.ParamTargets) <= 0 {
		return fmt.Errorf("持续治疗目标数 targets 须为正")
	}
	if basis := cfg.Optional(skill.ParamBasis, basisAttack); basis != basisAttack && basis != basisOwnerMaxHP {
		return fmt.Errorf("持续治疗基数 basis 只能为 0(攻击) 或 1(自身最大生命)")
	}
	return nil
}

// Apply 为目标施加按秒结算的持续治疗。
func (HOT) Apply(c skill.Context, _ skill.Unit) {
	cfg := c.ActionCfg()
	base := c.AttackPower()
	if cfg.Optional(skill.ParamBasis, basisAttack) == basisOwnerMaxHP {
		base = c.OwnerUnit().MaxHP()
	}
	amount := skill.ScalePermille(base, cfg.Param(skill.ParamTickRatio))
	seconds := cfg.Param(skill.ParamSeconds)
	if cfg.Has(skill.ParamTargets) {
		for _, target := range c.Injured(cfg.Param(skill.ParamTargets)) {
			c.Hot(target, amount, seconds)
		}
		return
	}
	c.Hot(c.OwnerUnit(), amount, seconds)
}
