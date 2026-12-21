// Package status 提供统一的持续伤害、叠层毒、引爆、转移、驱散、净化、减疗与暂缓伤害效果行为。
package status

import (
	"github.com/gogu-x/gogs/battle/battle/internal/skill"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
)

// Cleanse 优先解除目标身上的控制状态，成功解除后标记 Applied 并推送提示。
type Cleanse struct{}

// Apply 执行净化并按结果提交冷却标记。
func (Cleanse) Apply(c skill.Context) {
	if c.Clean(c.TargetUnit()) {
		c.SetApplied(true)
		c.Notice(c.TargetUnit())
	}
}

// Burn 按命中顺序为限定数量的敌人施加可转移的灼烧 DOT。
type Burn struct{}

// Apply 为命中目标施加灼烧状态。
func (Burn) Apply(c skill.Context) {
	for i, target := range c.HitTargets() {
		if int64(i) >= c.Params()[0] {
			break
		}
		burn := &skill.AuraInfo{Value: c.Params()[1], Count: 1, PerSource: true}
		c.ApplyAura(target, burn, c.Params()[2]*1000, pb.StatusType_STATUS_TYPE_DOT)
	}
}

// StackPoison 为目标叠加自身来源的毒层数并保留原有周期节奏。
type StackPoison struct{}

// Apply 先检查满层前事件，未消耗时叠加一层毒并派发 EventAfterEffect。
func (StackPoison) Apply(c skill.Context) {
	c.SetAura(c.OwnAura())
	if c.Emit(skill.EventBeforeStack) != 0 {
		return
	}
	next := &skill.AuraInfo{Count: 1, MaxStacks: c.Params()[0], PerSource: true}
	if prev := c.CurrentAura(); prev != nil {
		next.Count = min(prev.Count+1, next.MaxStacks)
		next.Next = prev.Next
	}
	next.Value = next.Count * c.Params()[1]
	c.ApplyAura(c.TargetUnit(), next, c.Params()[2]*1000, pb.StatusType_STATUS_TYPE_DOT)
	c.SetAura(next)
	c.Emit(skill.EventAfterEffect)
}

// BurstPoison 移除满层毒并立即结算一次追击。
type BurstPoison struct{}

// Apply 消耗毒状态并执行追击。
func (BurstPoison) Apply(c skill.Context) {
	c.RemoveAura()
	c.Attack(c.TargetUnit(), c.Params()[0], true)
}

// DetonateBurn 一次性结清灼烧剩余跳伤并追加固定系数伤害。
type DetonateBurn struct{}

// Apply 计算剩余跳数、移除灼烧并结算总伤害。
func (DetonateBurn) Apply(c skill.Context) {
	_, expires, interval := c.EventStatus()
	if interval <= 0 {
		return
	}
	ticks := max(0, (expires-c.CurrentAura().Next+interval)/interval)
	coefficient := c.CurrentAura().Value
	c.RemoveAura()
	amount := ticks*c.Base(c.TargetUnit(), coefficient) + c.Base(c.TargetUnit(), c.Params()[0])
	c.Hurt(c.TargetUnit(), amount)
}

// SpreadAura 移除阵亡者身上的持续状态并按剩余节奏转移给其他敌人。
type SpreadAura struct{}

// Apply 将状态转移给尚未持有同源状态的存活敌人。
func (SpreadAura) Apply(c skill.Context) {
	c.RemoveAura()
	left := c.Params()[0] + c.Extra()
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

// Apply 执行驱散与沉默判定。
func (DispelOrSilence) Apply(c skill.Context) {
	c.SetDispelled(c.Dispel())
	c.SetImmune(c.ControlImmune())
	c.SetDuration(c.Params()[0])
	curse := c.Emit(skill.EventBeforeEffect)
	if !c.IsDispelled() || curse != 0 {
		c.Silence(c.GetDuration())
		if curse != 0 && !c.IsImmune() {
			c.NoticeAs(c.TargetUnit(), curse)
		}
	} else {
		c.Notice(c.TargetUnit())
	}
	c.Emit(skill.EventAfterEffect)
}

// ReduceHealing 在受疗修正阶段降低治疗系数，或在叠满时发送提示。
type ReduceHealing struct{}

// Apply 扣除受疗系数或推送满层减疗提示。
func (ReduceHealing) Apply(c skill.Context) {
	if c.CurrentStage() == skill.PhaseHealing {
		*c.HealScalePtr() -= c.Params()[0]
		return
	}
	c.Notice(c.TargetUnit())
}

// DeferWound 将直接伤害暂缓为周期扣血，并在每跳均摊结算。
type DeferWound struct{}

// Apply 在受击前登记暂缓，在周期阶段均摊扣血并派发 EventAfterEffect。
func (DeferWound) Apply(c skill.Context) {
	if c.CurrentStage() != skill.PhasePeriodic {
		delayed := min(skill.ScalePermille(c.GetAmount(), c.Params()[0]), skill.ScalePermille(c.OwnerUnit().MaxHP(), c.Params()[2]))
		if delayed > 0 {
			c.DeferDamage(delayed, c.Params()[1])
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

// Apply 按比例削减暂缓余额并累加抵消次数。
func (CancelWound) Apply(c skill.Context) {
	a := c.CurrentAura()
	if a.Wound == nil {
		return
	}
	a.Value -= skill.ScalePermille(a.Value, c.Params()[0])
	a.Wound.Cancelled++
	c.Notice(c.TargetUnit())
}

// ChimeWound 按原始暂缓量与攻击力上限对全体存活敌人结算伤害。
type ChimeWound struct{}

// Apply 对存活敌方结算暂缓反响伤害。
func (ChimeWound) Apply(c skill.Context) {
	if c.CurrentAura() == nil || c.CurrentAura().Wound == nil {
		return
	}
	amount := min(skill.ScalePermille(c.CurrentAura().Wound.Original, c.Params()[0]), skill.ScalePermille(c.AttackPower(), c.Params()[1]))
	for _, enemy := range c.Enemies(nil, false) {
		c.Hurt(enemy, amount)
	}
}
