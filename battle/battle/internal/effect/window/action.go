// Package window 提供统一的配合窗口登记与印记记账/结算/升级/转移动作。
package window

import (
	"fmt"

	"github.com/gogu-x/gogs/battle/battle/internal/skill"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
)

// Open 登记技能级或目标级的配合截止时间窗口。
type Open struct{}

// SelfTargeted 声明该动作登记配合窗口而非作用于单位属性。
func (Open) SelfTargeted() bool { return true }

// Check 校验配合窗口时机与参数。
func (Open) Check(timing skill.EventType, _ pb.TargetRule, cfg *skill.ActionConfig) error {
	if timing != skill.EventAllyBasicHit && timing != skill.EventAllyCoreTriggered {
		return fmt.Errorf("配合窗口仅支持 EventAllyBasicHit 或 EventAllyCoreTriggered 时机")
	}
	if err := cfg.Require(skill.ParamWindowMS, skill.ParamScope); err != nil {
		return err
	}
	if cfg.Param(skill.ParamWindowMS) <= 0 {
		return fmt.Errorf("窗口时长 window_ms 须为正")
	}
	if scope := cfg.Param(skill.ParamScope); scope < 1 || scope > 2 {
		return fmt.Errorf("窗口范围 scope 只能为 1(技能级) 或 2(目标级)")
	}
	return nil
}

// Apply 按配置参数登记配合窗口。
func (Open) Apply(c skill.Context, _ skill.Unit) {
	const perTarget = 2
	cfg := c.ActionCfg()
	c.OpenWindow(cfg.Param(skill.ParamWindowMS), cfg.Param(skill.ParamScope) == perTarget)
}

// Mark 负责印记建标、直接伤害记账，以及到期或阵亡时的结算与转移联动。
type Mark struct{}

// SelfTargeted 声明该动作跨建标/记账/到期/阵亡多阶段运行。
func (Mark) SelfTargeted() bool { return true }

// Check 校验归墟印记的时机与参数。
func (Mark) Check(timing skill.EventType, _ pb.TargetRule, cfg *skill.ActionConfig) error {
	switch timing {
	case skill.EventFirstBasicDamage, skill.EventMarkRecord, skill.EventStatusExpired, skill.EventStatusOwnerDied:
	default:
		return fmt.Errorf("归墟印记仅支持首击建标、记账、到期或阵亡时机")
	}
	if err := cfg.Require(skill.ParamDurationMS, skill.ParamRecordRatio, skill.ParamAttackCap); err != nil {
		return err
	}
	if cfg.Param(skill.ParamDurationMS) <= 0 || cfg.Param(skill.ParamRecordRatio) <= 0 || cfg.Param(skill.ParamAttackCap) <= 0 {
		return fmt.Errorf("印记时长、记账比例和攻击上限须为正")
	}
	return nil
}

// Apply 按当前阶段建标、记账或结算印记伤害。
func (Mark) Apply(c skill.Context, _ skill.Unit) {
	record := skill.CurrentMark(c.CurrentAura())
	if c.CurrentStage() != skill.PhaseDefault && record == nil {
		return
	}
	cfg := c.ActionCfg()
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
		baseCap := cfg.Param(skill.ParamAttackCap)
		capRatio := baseCap
		if record.CapRatio > 0 {
			capRatio = record.CapRatio
		}
		c.SetAmount(skill.ScalePermille(record.Damage, cfg.Param(skill.ParamRecordRatio)))
		moved := c.Emit(skill.EventMarkTransfer)
		if c.CurrentStage() == skill.PhaseDied && moved == 0 {
			return
		}
		c.Hurt(c.TargetUnit(), min(c.GetAmount(), skill.ScalePermille(c.AttackPower(), capRatio)))
		if moved != 0 {
			c.NoticeAs(c.TargetUnit(), moved)
		}
		if mod := c.Linked(skill.EventMarkAccumulated); mod != 0 && capRatio != baseCap {
			c.NoticeAs(c.TargetUnit(), mod)
		}
	default:
		record = &skill.MarkRecord{Contributors: make(map[skill.Unit]bool)}
		c.ApplyAura(c.TargetUnit(), &skill.AuraInfo{State: record, PerSource: true}, cfg.Param(skill.ParamDurationMS), pb.StatusType_STATUS_TYPE_ATTRIBUTE_MODIFIER)
	}
}

// UpgradeMarkCap 在印记记录上锁定提升后的伤害上限比例。
type UpgradeMarkCap struct{}

// SelfTargeted 声明该动作修改当前印记账本上限。
func (UpgradeMarkCap) SelfTargeted() bool { return true }

// Check 校验印记上限提升时机与参数。
func (UpgradeMarkCap) Check(timing skill.EventType, _ pb.TargetRule, cfg *skill.ActionConfig) error {
	if timing != skill.EventMarkAccumulated {
		return fmt.Errorf("印记上限提升仅支持 EventMarkAccumulated 时机")
	}
	if err := cfg.Require(skill.ParamAttackCap); err != nil {
		return err
	}
	if cfg.Param(skill.ParamAttackCap) <= 0 {
		return fmt.Errorf("印记攻击上限 attack_cap 须为正")
	}
	return nil
}

// Apply 更新印记的 CapRatio 上限。
func (UpgradeMarkCap) Apply(c skill.Context, _ skill.Unit) {
	if record := skill.CurrentMark(c.CurrentAura()); record != nil {
		record.CapRatio = c.ActionCfg().Param(skill.ParamAttackCap)
	}
}

// TransferMark 将印记结算目标转移到低血敌人并按千分比放大结算伤害。
type TransferMark struct{}

// SelfTargeted 声明该动作重定向印记结算目标并修改上下文伤害值。
func (TransferMark) SelfTargeted() bool { return true }

// Check 校验印记转移时机与参数。
func (TransferMark) Check(timing skill.EventType, _ pb.TargetRule, cfg *skill.ActionConfig) error {
	if timing != skill.EventMarkTransfer {
		return fmt.Errorf("印记转移仅支持 EventMarkTransfer 时机")
	}
	if err := cfg.Require(skill.ParamBonusRatio); err != nil {
		return err
	}
	if cfg.Param(skill.ParamBonusRatio) <= 0 {
		return fmt.Errorf("转移增伤千分比 bonus_ratio 须为正")
	}
	return nil
}

// Apply 重定向印记目标并放大待结算伤害。
func (TransferMark) Apply(c skill.Context, _ skill.Unit) {
	targets := c.Enemies(nil, true)
	if len(targets) == 0 {
		return
	}
	c.SetTargetUnit(targets[0])
	c.SetAmount(skill.ScalePermille(c.GetAmount(), 1000+c.ActionCfg().Param(skill.ParamBonusRatio)))
}
