// Package window 提供统一的配合窗口登记与印记记账/结算/升级/转移效果行为。
package window

import (
	"github.com/gogu-x/gogs/battle/battle/internal/skill"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
)

// Open 登记技能级或目标级的配合截止时间窗口。
type Open struct{}

// Apply 按配置参数登记配合窗口。
func (Open) Apply(c skill.Context) {
	const perTarget = 2
	c.OpenWindow(c.Params()[0], c.Params()[1] == perTarget)
}

// Mark 负责印记建标、直接伤害记账，以及到期或阵亡时的结算与转移联动。
type Mark struct{}

// Apply 按当前阶段建标、记账或结算印记伤害。
func (Mark) Apply(c skill.Context) {
	record := skill.CurrentMark(c.CurrentAura())
	if c.CurrentStage() != skill.PhaseDefault && record == nil {
		return
	}
	switch c.CurrentStage() {
	case skill.PhaseRecord:
		record.Damage += c.GetAmount()
		if !c.FirstHit() || record.CapRatio > 0 {
			return
		}
		record.Contributors[c.ActorUnit()] = true
		if c.ActorUnit() == c.OwnerUnit() {
			record.OwnHits++
		}
		c.Emit(skill.EventMarkAccumulated)
	case skill.PhaseExpired, skill.PhaseDied:
		capRatio := c.Params()[2]
		if record.CapRatio > 0 {
			capRatio = record.CapRatio
		}
		c.SetAmount(skill.ScalePermille(record.Damage, c.Params()[1]))
		moved := c.Emit(skill.EventMarkTransfer)
		if c.CurrentStage() == skill.PhaseDied && moved == 0 {
			return
		}
		c.Hurt(c.TargetUnit(), min(c.GetAmount(), skill.ScalePermille(c.AttackPower(), capRatio)))
		if moved != 0 {
			c.NoticeAs(c.TargetUnit(), moved)
		}
		if mod := c.Linked(skill.EventMarkAccumulated); mod != 0 && capRatio != c.Params()[2] {
			c.NoticeAs(c.TargetUnit(), mod)
		}
	default:
		record = &skill.MarkRecord{Contributors: make(map[skill.Unit]bool)}
		c.ApplyAura(c.TargetUnit(), &skill.AuraInfo{State: record, PerSource: true}, c.Params()[0], pb.StatusType_STATUS_TYPE_ATTRIBUTE_MODIFIER)
	}
}

// UpgradeMarkCap 在印记记录上锁定提升后的伤害上限比例。
type UpgradeMarkCap struct{}

// Apply 更新印记的 CapRatio 上限。
func (UpgradeMarkCap) Apply(c skill.Context) {
	if record := skill.CurrentMark(c.CurrentAura()); record != nil {
		record.CapRatio = c.Params()[0]
	}
}

// TransferMark 将印记结算目标转移到低血敌人并按千分比放大结算伤害。
type TransferMark struct{}

// Apply 重定向印记目标并放大待结算伤害。
func (TransferMark) Apply(c skill.Context) {
	targets := c.Enemies(nil, true)
	if len(targets) == 0 {
		return
	}
	c.SetTargetUnit(targets[0])
	c.SetAmount(skill.ScalePermille(c.GetAmount(), 1000+c.Params()[0]))
}
