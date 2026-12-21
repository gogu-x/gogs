package timedbonus

import (
	"github.com/gogu-x/gogs/battle/battle/internal/skill"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
)

// ReserveHit 统一为目标保留下一次普攻或主动技能的附加伤害/追击。
type ReserveHit struct {
	TargetOwner    bool              // true 表示给持有者自身，false 表示给当前目标。
	Kind           skill.StatusBonus // 附伤类型（固定伤害 / 普攻追击 / 主动追击）。
	Priority       int               // 同次出手多附伤的执行优先级。
	UseDurationCtx bool              // true 表示沿用 c.GetDuration() 作为持续时间。
	DurationIdx    int               // 非 UseDurationCtx 时持续时间所在参数下标。
	ValueIdx       int               // 系数或比例所在参数下标。
	ScaleEvent     bool              // true 表示按 c.GetAmount() * P[ValueIdx]‰ 计算附伤值。
	CapAttackIdx   int               // >0 时按持有者攻击力 P[idx]‰ 限制上限。
	KeepMax        bool              // true 表示与目标已有同源附伤取较大值。
	DispelWithSrc  bool              // true 表示随来源增益被驱散时一并移除。
}

// Apply 计算附伤值与持续时间并写入目标的保留命中状态。
func (r ReserveHit) Apply(c skill.Context) {
	target := c.TargetUnit()
	if r.TargetOwner {
		target = c.OwnerUnit()
	}
	duration := c.GetDuration()
	if !r.UseDurationCtx {
		duration = c.Params()[r.DurationIdx]
	}
	value := c.Params()[r.ValueIdx]
	if r.ScaleEvent {
		value = skill.ScalePermille(c.GetAmount(), value)
	}
	if r.CapAttackIdx > 0 {
		value = min(value, skill.ScalePermille(c.AttackPower(), c.Params()[r.CapAttackIdx]))
	}
	if r.KeepMax {
		value = max(value, c.StatusValue(target))
	}
	var dispelWith int32
	if r.DispelWithSrc {
		dispelWith = c.GetSourceID()
	}
	c.ReserveHit(target, duration, r.Kind, value, r.Priority, dispelWith)
}

// ForceCrit 按普攻前、确认命中、出手后三个阶段执行必暴与后置联动。
type ForceCrit struct{}

// Apply 按当前阶段施加必暴、确认命中或派发后续联动。
func (ForceCrit) Apply(c skill.Context) {
	switch c.CurrentStage() {
	case skill.PhaseBeforeHit:
		c.ForceCritical()
	case skill.PhaseConfirmed:
		c.ConfirmHit()
	case skill.PhaseAfterHit:
		c.Emit(skill.EventAfterEffect)
	}
}

// AddCoreCharge 为持有者指定核心类型补充积攒值。
type AddCoreCharge struct {
	CoreKind pb.EffectType
}

// Apply 补充核心积攒值并推送提示。
func (a AddCoreCharge) Apply(c skill.Context) {
	c.AddCharge(a.CoreKind, c.Params()[0])
	c.Notice(c.OwnerUnit())
}
