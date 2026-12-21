// Package heal 提供统一的单体治疗、群体治疗与持续治疗（HOT）效果行为。
package heal

import "github.com/gogu-x/gogs/battle/battle/internal/skill"

// TargetMode 指定治疗目标的选取方式。
type TargetMode uint8

const (
	TargetCurrent         TargetMode = iota // 沿用当前目标。
	TargetLowestAlly                        // 生命比例最低的存活友方。
	TargetOtherLowestAlly                   // 除当前目标外生命比例最低的受伤友方。
	TargetOwner                             // 持有者自身。
	TargetActor                             // 事件发起者。
)

// Basis 指定治疗数值的计算基数。
type Basis uint8

const (
	BasisAttack      Basis = iota // 持有者攻击力。
	BasisOwnerMaxHP               // 持有者最大生命。
	BasisEventAmount              // 上游事件结算值。
)

// Direct 实现参数化的直接治疗行为，统一覆盖各类单体治疗被动。
type Direct struct {
	Target              TargetMode
	Basis               Basis
	DirectEvent         bool // 是否作为直接治疗参与联动。
	BeforeEffect        bool // 治疗前是否派发 EventBeforeEffect。
	BeforeIsCoefficient bool // BeforeEffect 阶段是否以系数而非最终量传递。
	AfterEffect         bool // 治疗后是否派发 EventAfterEffect。
	AfterUsesAttack     bool // AfterEffect 前是否把治疗前攻击力写入 Amount。
	AfterUsesActual     bool // AfterEffect 前是否把实际回血量写入 Amount。
	EmitOverflow        bool // 是否将溢出治疗量派发给 EventHealOverflow。
	ApplyOnHealed       bool // 是否仅在实际回血大于 0 时标记 Applied。
	CapByOwnerMaxHPIdx  int  // >0 时按 P[idx]‰ 持有者最大生命限制治疗上限。
	SameTargetRatioIdx  int  // >0 时若 Actor==Target 改用 P[idx] 作为千分比。
}

// Apply 按配置选取目标、计算治疗量、执行治疗并按需派发联动。
func (d Direct) Apply(c skill.Context) {
	target := d.pickTarget(c)
	if target == nil || !target.Alive() {
		return
	}
	if d.Target == TargetOtherLowestAlly && target.HP() >= target.MaxHP() {
		return
	}
	if d.Target == TargetLowestAlly {
		c.SetTargetUnit(target)
	}

	ratio := c.Params()[0]
	if d.SameTargetRatioIdx > 0 && c.ActorUnit() == c.TargetUnit() {
		ratio = c.Params()[d.SameTargetRatioIdx]
	}

	var attackBefore int64
	if d.AfterUsesAttack {
		attackBefore = c.AttackPower()
	}

	var enhanced int32
	var raw int64
	if d.BeforeEffect && d.BeforeIsCoefficient {
		c.SetAmount(ratio)
		enhanced = c.Emit(skill.EventBeforeEffect)
		raw = skill.ScalePermille(c.AttackPower(), c.GetAmount())
	} else {
		raw = d.calcAmount(c, ratio, attackBefore)
		if d.BeforeEffect {
			c.SetAmount(raw)
			enhanced = c.Emit(skill.EventBeforeEffect)
			raw = c.GetAmount()
		}
	}

	var adjusted int64
	if d.EmitOverflow {
		adjusted = c.HealingAmount(target, raw)
	}
	actual := c.Heal(target, raw, d.DirectEvent)
	if d.ApplyOnHealed && actual > 0 {
		c.SetApplied(true)
	}
	if enhanced != 0 {
		if !d.BeforeIsCoefficient || c.GetAmount() != ratio {
			c.NoticeAs(target, enhanced)
		}
	}
	if d.AfterUsesAttack {
		c.SetAmount(attackBefore)
	} else if d.AfterUsesActual {
		c.SetAmount(actual)
	}
	if d.AfterEffect {
		c.Emit(skill.EventAfterEffect)
	}
	if d.EmitOverflow {
		c.SetAmount(adjusted - actual)
		c.Emit(skill.EventHealOverflow)
	}
}

// pickTarget 按目标模式选出治疗对象。
func (d Direct) pickTarget(c skill.Context) skill.Unit {
	switch d.Target {
	case TargetLowestAlly:
		return c.Lowest(nil)
	case TargetOtherLowestAlly:
		return c.Lowest(c.TargetUnit())
	case TargetOwner:
		return c.OwnerUnit()
	case TargetActor:
		return c.ActorUnit()
	default:
		return c.TargetUnit()
	}
}

// calcAmount 按基数与上限计算单次治疗量。
func (d Direct) calcAmount(c skill.Context, ratio, attackBefore int64) int64 {
	var base int64
	switch d.Basis {
	case BasisOwnerMaxHP:
		base = c.OwnerUnit().MaxHP()
	case BasisEventAmount:
		base = c.GetAmount()
	default:
		if attackBefore > 0 {
			base = attackBefore
		} else {
			base = c.AttackPower()
		}
	}
	amount := skill.ScalePermille(base, ratio)
	if d.CapByOwnerMaxHPIdx > 0 {
		limit := skill.ScalePermille(c.OwnerUnit().MaxHP(), c.Params()[d.CapByOwnerMaxHPIdx])
		amount = min(amount, limit)
	}
	return amount
}

// Group 实现参数化的群体治疗行为（受伤友方群疗或施法配对双人治疗）。
type Group struct {
	PairedTargets bool // true 表示治疗 Actor 与 Target（去重），否则按 P[0] 选受伤友方。
	ApplyOnHealed bool // 仅实际回血时标记 Applied。
	EmitAfterEach bool // 群疗后逐目标派发 EventAfterEffect。
}

// Apply 选取目标列表执行群体治疗并按需派发后续联动。
func (g Group) Apply(c skill.Context) {
	if g.PairedTargets {
		targets := []skill.Unit{c.ActorUnit()}
		if c.TargetUnit() != c.ActorUnit() {
			targets = append(targets, c.TargetUnit())
		}
		c.GroupHeal(targets, skill.ScalePermille(c.AttackPower(), c.Params()[0]))
		if g.EmitAfterEach {
			for _, target := range targets {
				c.SetTargetUnit(target)
				c.Emit(skill.EventAfterEffect)
			}
		}
		return
	}
	if c.GroupHeal(c.Injured(c.Params()[0]), skill.ScalePermille(c.AttackPower(), c.Params()[1])) && g.ApplyOnHealed {
		c.SetApplied(true)
	}
}

// HOT 实现参数化的持续治疗行为。
type HOT struct {
	OwnerOnly bool // true 表示按自身最大生命给自己上 HOT，否则按攻击力给受伤友方上 HOT。
}

// Apply 为目标施加按秒结算的持续治疗。
func (h HOT) Apply(c skill.Context) {
	if h.OwnerOnly {
		c.Hot(c.OwnerUnit(), skill.ScalePermille(c.OwnerUnit().MaxHP(), c.Params()[0]), c.Params()[1])
		return
	}
	for _, target := range c.Injured(c.Params()[0]) {
		c.Hot(target, skill.ScalePermille(c.AttackPower(), c.Params()[1]), c.Params()[2])
	}
}
