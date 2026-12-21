// Package core 实现冰爆与天雷核心的伤害前置修饰和结算后联动行为。
package core

import (
	"github.com/gogu-x/gogs/battle/battle/internal/skill"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
)

// ApplyStatus 按配置给目标施加核心联动状态。
type ApplyStatus struct{}

// Apply 施加当前步骤绑定的状态。
func (ApplyStatus) Apply(c skill.Context) { c.ApplyStepStatus() }

// AddBonusDamage 在核心伤害结算前累加额外伤害系数。
type AddBonusDamage struct{}

// Apply 累加核心伤害系数。
func (AddBonusDamage) Apply(c skill.Context) {
	if bonus := c.StepBonusDamagePermille(); bonus > 0 {
		c.SetAmount(c.GetAmount() + bonus)
	}
}

// ExtraDamage 按指定战报类型追加核心伤害。
type ExtraDamage struct {
	Kind pb.EffectType
}

// Apply 结算追加核心伤害。
func (e ExtraDamage) Apply(c skill.Context) { c.ApplyStepDamage(e.Kind, false) }

// HealAndStatus 治疗自身并施加核心联动状态。
type HealAndStatus struct{}

// Apply 执行自身治疗并施加状态。
func (HealAndStatus) Apply(c skill.Context) {
	c.ApplyStepHealSelf()
	c.ApplyStepStatus()
}

// ChargeOtherCore 任一核心触发后为另一核心补充积攒。
type ChargeOtherCore struct{}

// Apply 为来源列表中除当前核心外的其他核心补充积攒值。
func (ChargeOtherCore) Apply(c skill.Context) {
	gain := c.StepBonusChargeGain()
	if gain <= 0 {
		return
	}
	for _, id := range c.Sources() {
		if id != c.GetSourceID() {
			c.AddSkillCharge(id, gain, c.StepExtraChancePermille())
		}
	}
}

// DamageAndStatus 双核心共鸣后先结算范围伤害再施加控制状态。
type DamageAndStatus struct {
	Kind pb.EffectType
}

// Apply 先结算伤害再施加状态。
func (d DamageAndStatus) Apply(c skill.Context) {
	c.ApplyStepDamage(d.Kind, false)
	c.ApplyStepStatus()
}

// before 声明核心伤害前修饰。
func before(e skill.Effect) skill.CoreHandler {
	return skill.CoreHandler{Handler: e.Apply, Timing: skill.EventBeforeCoreDamage}
}

// after 声明核心结算后联动。
func after(e skill.Effect) skill.CoreHandler {
	return skill.CoreHandler{Handler: e.Apply, Timing: skill.EventAfterCore}
}

var handlers = map[skill.EffectType]skill.CoreHandler{
	skill.EffectFrost:          after(ApplyStatus{}),
	skill.EffectShatter:        before(AddBonusDamage{}),
	skill.EffectIcicle:         after(ExtraDamage{Kind: pb.EffectType_EFFECT_TYPE_ICE_BURST}),
	skill.EffectIceArmor:       after(HealAndStatus{}),
	skill.EffectThunderHaste:   after(ApplyStatus{}),
	skill.EffectShock:          after(ApplyStatus{}),
	skill.EffectNineThunder:    before(AddBonusDamage{}),
	skill.EffectThunderSilence: after(ApplyStatus{}),
	skill.EffectFrostLink:      after(ChargeOtherCore{}),
	skill.EffectFrostThunder:   after(DamageAndStatus{Kind: pb.EffectType_EFFECT_TYPE_DAMAGE}),
}

// Lookup 返回核心效果处理器及其时机。
func Lookup(kind skill.EffectType) (skill.CoreHandler, bool) {
	handler, ok := handlers[kind]
	return handler, ok
}
