// Package status 提供统一的持续伤害、叠层毒、引爆、转移、驱散、净化、减疗与暂缓伤害动作。
package status

import (
	"fmt"

	"github.com/gogu-x/gogs/battle/battle/internal/skill"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
)

// Cleanse 优先解除目标身上的控制状态，默认成功解除后标记 Applied 并推送提示。
type Cleanse struct{}

// Check 校验净化参数。
func (Cleanse) Check(_ skill.EventType, _ pb.TargetRule, cfg *skill.ActionConfig) error {
	if err := cfg.Allow(nil, []skill.ParamKey{skill.ParamApplyFlag, skill.ParamNotice}); err != nil {
		return err
	}
	for _, flag := range []skill.ParamKey{skill.ParamApplyFlag, skill.ParamNotice} {
		if v := cfg.Optional(flag, 1); v < 0 || v > 1 {
			return fmt.Errorf("标志参数 %s 只能为 0 或 1", flag)
		}
	}
	return nil
}

// Apply 执行净化并按配置提交冷却标记与提示。
func (Cleanse) Apply(c skill.Context, target skill.Unit) {
	cfg := c.ActionCfg()
	if c.Clean(target) {
		if cfg.Optional(skill.ParamApplyFlag, 1) == 1 {
			c.SetApplied(true)
		}
		if cfg.Optional(skill.ParamNotice, 1) == 1 {
			c.Notice(target)
		}
	}
}

// Burn 按命中顺序为限定数量的敌人施加可转移的灼烧 DOT。
type Burn struct{}

// SelfTargeted 声明该动作读取本次攻击命中列表。
func (Burn) SelfTargeted() bool { return true }

// Check 校验灼烧时机与参数。
func (Burn) Check(timing skill.EventType, _ pb.TargetRule, cfg *skill.ActionConfig) error {
	if timing != skill.EventActiveHit {
		return fmt.Errorf("灼烧仅支持 EventActiveHit 时机")
	}
	if err := cfg.Require(skill.ParamTargets, skill.ParamTickRatio, skill.ParamSeconds); err != nil {
		return err
	}
	if cfg.Param(skill.ParamTargets) <= 0 || cfg.Param(skill.ParamTickRatio) <= 0 || cfg.Param(skill.ParamSeconds) <= 0 {
		return fmt.Errorf("灼烧目标数、每跳系数和持续秒数须为正")
	}
	return nil
}

// Apply 为命中目标施加灼烧状态。
func (Burn) Apply(c skill.Context, _ skill.Unit) {
	cfg := c.ActionCfg()
	limit, ratio, durMS := cfg.Param(skill.ParamTargets), cfg.Param(skill.ParamTickRatio), cfg.Param(skill.ParamSeconds)*1000
	for i, target := range c.HitTargets() {
		if int64(i) >= limit {
			break
		}
		burn := &skill.AuraInfo{Value: ratio, Count: 1, PerSource: true}
		c.ApplyAura(target, burn, durMS, pb.StatusType_STATUS_TYPE_DOT)
	}
}

// StackPoison 为目标叠加自身来源的毒层数并保留原有周期节奏。
type StackPoison struct{}

// Check 校验叠毒参数。
func (StackPoison) Check(_ skill.EventType, _ pb.TargetRule, cfg *skill.ActionConfig) error {
	if err := cfg.Require(skill.ParamStacks, skill.ParamTickRatio, skill.ParamSeconds); err != nil {
		return err
	}
	if cfg.Param(skill.ParamStacks) <= 0 || cfg.Param(skill.ParamTickRatio) <= 0 || cfg.Param(skill.ParamSeconds) <= 0 {
		return fmt.Errorf("叠毒上限、每层系数和持续秒数须为正")
	}
	return nil
}

// Apply 先检查满层前事件，未消耗时叠加一层毒并派发 EventAfterEffect。
func (StackPoison) Apply(c skill.Context, target skill.Unit) {
	cfg := c.ActionCfg()
	c.SetAura(c.OwnAura())
	if c.Emit(skill.EventBeforeStack) != 0 {
		return
	}
	next := &skill.AuraInfo{Count: 1, MaxStacks: cfg.Param(skill.ParamStacks), PerSource: true}
	if prev := c.CurrentAura(); prev != nil {
		next.Count = min(prev.Count+1, next.MaxStacks)
		next.Next = prev.Next
	}
	next.Value = next.Count * cfg.Param(skill.ParamTickRatio)
	c.ApplyAura(target, next, cfg.Param(skill.ParamSeconds)*1000, pb.StatusType_STATUS_TYPE_DOT)
	c.SetAura(next)
	c.Emit(skill.EventAfterEffect)
}

// BurstPoison 移除满层毒并立即结算一次追击。
type BurstPoison struct{}

// SelfTargeted 声明该动作在满层前事件消耗当前目标的毒状态。
func (BurstPoison) SelfTargeted() bool { return true }

// Check 校验毒爆时机与参数。
func (BurstPoison) Check(timing skill.EventType, _ pb.TargetRule, cfg *skill.ActionConfig) error {
	if timing != skill.EventBeforeStack {
		return fmt.Errorf("毒爆仅支持 EventBeforeStack 时机")
	}
	if err := cfg.Require(skill.ParamCoefficient); err != nil {
		return err
	}
	if cfg.Param(skill.ParamCoefficient) <= 0 {
		return fmt.Errorf("毒爆系数须为正")
	}
	return nil
}

// Apply 消耗毒状态并执行追击。
func (BurstPoison) Apply(c skill.Context, _ skill.Unit) {
	c.RemoveAura()
	c.Attack(c.TargetUnit(), c.ActionCfg().Param(skill.ParamCoefficient), true)
}

// DetonateBurn 一次性结清灼烧剩余跳伤并追加固定系数伤害。
type DetonateBurn struct{}

// SelfTargeted 声明该动作消费当前事件绑定的灼烧状态。
func (DetonateBurn) SelfTargeted() bool { return true }

// Check 校验熔心引爆时机与参数。
func (DetonateBurn) Check(timing skill.EventType, _ pb.TargetRule, cfg *skill.ActionConfig) error {
	if timing != skill.EventBasicStatusHit {
		return fmt.Errorf("引爆灼烧仅支持 EventBasicStatusHit 时机")
	}
	if err := cfg.Require(skill.ParamCoefficient); err != nil {
		return err
	}
	if cfg.Param(skill.ParamCoefficient) <= 0 {
		return fmt.Errorf("引爆额外伤害系数须为正")
	}
	return nil
}

// Apply 计算剩余跳数、移除灼烧并结算总伤害。
func (DetonateBurn) Apply(c skill.Context, _ skill.Unit) {
	_, expires, interval := c.EventStatus()
	if interval <= 0 {
		return
	}
	ticks := max(0, (expires-c.CurrentAura().Next+interval)/interval)
	coefficient := c.CurrentAura().Value
	c.RemoveAura()
	amount := ticks*c.Base(c.TargetUnit(), coefficient) + c.Base(c.TargetUnit(), c.ActionCfg().Param(skill.ParamCoefficient))
	c.Hurt(c.TargetUnit(), amount)
}

// SpreadAura 移除阵亡者身上的持续状态并按剩余节奏转移给其他敌人。
type SpreadAura struct{}

// SelfTargeted 声明该动作在目标阵亡时转移状态给其他存活敌人。
func (SpreadAura) SelfTargeted() bool { return true }

// Check 校验状态转移时机与参数。
func (SpreadAura) Check(timing skill.EventType, _ pb.TargetRule, cfg *skill.ActionConfig) error {
	if timing != skill.EventStatusOwnerDied {
		return fmt.Errorf("持续状态转移仅支持 EventStatusOwnerDied 时机")
	}
	if err := cfg.Allow([]skill.ParamKey{skill.ParamTargets}, []skill.ParamKey{skill.ParamExtraChance}); err != nil {
		return err
	}
	if cfg.Param(skill.ParamTargets) <= 0 {
		return fmt.Errorf("转移目标数须为正")
	}
	if chance := cfg.Optional(skill.ParamExtraChance, 0); chance < 0 || chance > 1000 {
		return fmt.Errorf("额外目标概率须在 0 至 1000 之间")
	}
	return nil
}

// Apply 将状态转移给尚未持有同源状态的存活敌人。
func (SpreadAura) Apply(c skill.Context, _ skill.Unit) {
	cfg := c.ActionCfg()
	c.RemoveAura()
	left := cfg.Param(skill.ParamTargets) + c.ExtraChance(int32(cfg.Optional(skill.ParamExtraChance, 0)))
	for _, enemy := range c.Enemies(nil, false) {
		if enemy.HasAura(c.GetSourceID()) {
			continue
		}
		transferred := *c.CurrentAura()
		transferred.Count--
		c.TransferAura(enemy, transferred)
		c.Notice(enemy)
		left--
		if left == 0 {
			break
		}
	}
}

// DispelOrSilence 先驱散目标增益，再按驱散结果与前置联动施加沉默。
type DispelOrSilence struct{}

// Check 校验驱散或沉默时机与参数。
func (DispelOrSilence) Check(timing skill.EventType, _ pb.TargetRule, cfg *skill.ActionConfig) error {
	if timing != skill.EventActiveHit {
		return fmt.Errorf("驱散或沉默仅支持 EventActiveHit 时机")
	}
	if err := cfg.Require(skill.ParamSilenceMS); err != nil {
		return err
	}
	if cfg.Param(skill.ParamSilenceMS) <= 0 {
		return fmt.Errorf("沉默时长 silence_ms 须为正")
	}
	return nil
}

// Apply 执行驱散与沉默判定。
func (DispelOrSilence) Apply(c skill.Context, target skill.Unit) {
	c.SetDispelled(c.Dispel())
	c.SetImmune(c.ControlImmune())
	c.SetDuration(c.ActionCfg().Param(skill.ParamSilenceMS))
	curse := c.Emit(skill.EventBeforeEffect)
	if !c.IsDispelled() || curse != 0 {
		c.Silence(c.GetDuration())
		if curse != 0 && !c.IsImmune() {
			c.NoticeAs(target, curse)
		}
	} else {
		c.Notice(target)
	}
	c.Emit(skill.EventAfterEffect)
}

// ReduceHealing 在受疗修正阶段降低治疗系数，或在叠满时发送提示。
type ReduceHealing struct{}

// SelfTargeted 声明该动作直接修改受疗修正系数或推送提示。
func (ReduceHealing) SelfTargeted() bool { return true }

// Check 校验受疗修正时机与参数。
func (ReduceHealing) Check(timing skill.EventType, _ pb.TargetRule, cfg *skill.ActionConfig) error {
	if timing != skill.EventHealingModifier && timing != skill.EventAfterEffect {
		return fmt.Errorf("受疗修正仅支持 EventHealingModifier 或 EventAfterEffect 时机")
	}
	if err := cfg.Require(skill.ParamReductionRatio); err != nil {
		return err
	}
	if cfg.Param(skill.ParamReductionRatio) <= 0 {
		return fmt.Errorf("减疗比例 reduction_ratio 须为正")
	}
	return nil
}

// Apply 扣除受疗系数或推送满层减疗提示。
func (ReduceHealing) Apply(c skill.Context, _ skill.Unit) {
	if c.CurrentStage() == skill.PhaseHealing {
		*c.HealScalePtr() -= c.ActionCfg().Param(skill.ParamReductionRatio)
		return
	}
	c.Notice(c.TargetUnit())
}

// DeferWound 将直接伤害暂缓为周期扣血，并在每跳均摊结算。
type DeferWound struct{}

// SelfTargeted 声明该动作在受击前与周期扣血两阶段操作暂缓伤害状态。
func (DeferWound) SelfTargeted() bool { return true }

// Check 校验暂缓伤害时机与参数。
func (DeferWound) Check(timing skill.EventType, _ pb.TargetRule, cfg *skill.ActionConfig) error {
	if timing != skill.EventBeforeHPLoss && timing != skill.EventDeferredTick {
		return fmt.Errorf("暂缓伤害仅支持 EventBeforeHPLoss 或 EventDeferredTick 时机")
	}
	if err := cfg.Require(skill.ParamDeferRatio, skill.ParamSeconds, skill.ParamHPCap); err != nil {
		return err
	}
	if cfg.Param(skill.ParamDeferRatio) <= 0 || cfg.Param(skill.ParamSeconds) <= 0 || cfg.Param(skill.ParamHPCap) <= 0 {
		return fmt.Errorf("暂缓比例、秒数与生命上限须为正")
	}
	return nil
}

// Apply 在受击前登记暂缓，在周期阶段均摊扣血并派发 EventAfterEffect。
func (DeferWound) Apply(c skill.Context, _ skill.Unit) {
	cfg := c.ActionCfg()
	if c.CurrentStage() != skill.PhasePeriodic {
		delayed := min(skill.ScalePermille(c.GetAmount(), cfg.Param(skill.ParamDeferRatio)), skill.ScalePermille(c.OwnerUnit().MaxHP(), cfg.Param(skill.ParamHPCap)))
		if delayed > 0 {
			c.DeferDamage(delayed, cfg.Param(skill.ParamSeconds))
			c.SetApplied(true)
		}
		return
	}
	a := c.CurrentAura()
	if a == nil || a.Wound == nil || a.Wound.Ticks <= 0 {
		return
	}
	amount := a.Value / a.Wound.Ticks
	a.Value -= amount
	a.Wound.Ticks--
	c.PeriodicDamage(amount)
	c.Emit(skill.EventAfterEffect)
}

// CancelWound 在直接受疗时按比例抵消尚未扣除的暂缓伤害。
type CancelWound struct{}

// SelfTargeted 声明该动作修改当前暂缓伤害状态余额。
func (CancelWound) SelfTargeted() bool { return true }

// Check 校验抵消暂缓伤害时机与参数。
func (CancelWound) Check(timing skill.EventType, _ pb.TargetRule, cfg *skill.ActionConfig) error {
	if timing != skill.EventDirectHealReceived {
		return fmt.Errorf("抵消暂缓伤害仅支持 EventDirectHealReceived 时机")
	}
	if err := cfg.Require(skill.ParamCancelRatio); err != nil {
		return err
	}
	if cfg.Param(skill.ParamCancelRatio) <= 0 {
		return fmt.Errorf("抵消比例 cancel_ratio 须为正")
	}
	return nil
}

// Apply 按比例削减暂缓余额并累加抵消次数。
func (CancelWound) Apply(c skill.Context, _ skill.Unit) {
	a := c.CurrentAura()
	if a == nil || a.Wound == nil {
		return
	}
	a.Value -= skill.ScalePermille(a.Value, c.ActionCfg().Param(skill.ParamCancelRatio))
	a.Wound.Cancelled++
	c.Notice(c.TargetUnit())
}

// ChimeWound 按原始暂缓量与攻击力上限对全体存活敌人结算伤害。
type ChimeWound struct{}

// SelfTargeted 声明该动作自行遍历全体存活敌人。
func (ChimeWound) SelfTargeted() bool { return true }

// Check 校验暂缓反响伤害时机与参数。
func (ChimeWound) Check(timing skill.EventType, _ pb.TargetRule, cfg *skill.ActionConfig) error {
	if timing != skill.EventAfterEffect {
		return fmt.Errorf("暂缓反响伤害仅支持 EventAfterEffect 时机")
	}
	if err := cfg.Require(skill.ParamDeferredRatio, skill.ParamAttackCap); err != nil {
		return err
	}
	if cfg.Param(skill.ParamDeferredRatio) <= 0 || cfg.Param(skill.ParamAttackCap) <= 0 {
		return fmt.Errorf("反响比例与攻击上限须为正")
	}
	return nil
}

// Apply 对存活敌方结算暂缓反响伤害。
func (ChimeWound) Apply(c skill.Context, _ skill.Unit) {
	if c.CurrentAura() == nil || c.CurrentAura().Wound == nil {
		return
	}
	cfg := c.ActionCfg()
	amount := min(skill.ScalePermille(c.CurrentAura().Wound.Original, cfg.Param(skill.ParamDeferredRatio)), skill.ScalePermille(c.AttackPower(), cfg.Param(skill.ParamAttackCap)))
	for _, enemy := range c.Enemies(nil, false) {
		c.Hurt(enemy, amount)
	}
}
