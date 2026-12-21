// Package condition 汇总 5 个通用条件检测行为包，统一提供条件表编译、参数校验与只读分组求值。
package condition

import (
	"github.com/gogu-x/gogs/battle/battle/internal/condition/combat"
	"github.com/gogu-x/gogs/battle/battle/internal/condition/param"
	"github.com/gogu-x/gogs/battle/battle/internal/condition/runtime"
	"github.com/gogu-x/gogs/battle/battle/internal/condition/status"
	"github.com/gogu-x/gogs/battle/battle/internal/condition/unit"
	"github.com/gogu-x/gogs/battle/battle/internal/condition/window"
	"github.com/gogu-x/gogs/battle/battle/internal/skill"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
)

// Behavior 是所有条件检测行为包的统一行为接口。
type Behavior interface {
	Match(skill.Context, param.Args) bool
}

type definition struct {
	behavior Behavior
	valid    func(param.Args) bool
	events   []skill.EventType
}

// define 注册上下文受限的条件，未限制时机时可用于任意同步事件。
func define(behavior Behavior, valid func(param.Args) bool, events ...skill.EventType) definition {
	return definition{behavior, valid, events}
}

// validNoArgs 拒绝无参条件上多填的任何参数。
func validNoArgs(p param.Args) bool { return p == (param.Args{}) }

// validNumber 校验非负阈值和必填比较运算。
func validNumber(p param.Args) bool {
	return p.Compare >= skill.CompareEqual && p.Compare <= skill.CompareAtMost && p.Value >= 0 && p.Ref == 0
}

// validRatio 校验千分比阈值及比较方式。
func validRatio(p param.Args) bool { return validNumber(p) && p.Value > 0 && p.Value <= 1000 }

// validPositive 校验固定使用方式的正数参数。
func validPositive(p param.Args) bool {
	return p.Value > 0 && p.Ref == 0 && p.Compare == skill.CompareNone
}

// validPercent 校验固定方向的千分比阈值。
func validPercent(p param.Args) bool { return validPositive(p) && p.Value <= 1000 }

// validReference 限定参数只填写引用对象。
func validReference(p param.Args) bool { return p.Value == 0 && p.Compare == skill.CompareNone }

// validUnitRef 校验事件内可选的单位引用。
func validUnitRef(p param.Args) bool {
	return validReference(p) && p.Ref >= param.Owner && p.Ref <= param.Actor
}

// validOtherRef 校验与持有者比较的另一方。
func validOtherRef(p param.Args) bool { return validUnitRef(p) && p.Ref != param.Owner }

// validStatusRef 校验状态类型。
func validStatusRef(p param.Args) bool {
	return validReference(p) && skill.ValidControlStatus(pb.StatusType(p.Ref))
}

// validCoreRef 校验积攒核心类型。
func validCoreRef(p param.Args) bool {
	kind := pb.EffectType(p.Ref)
	return validReference(p) && (kind == pb.EffectType_EFFECT_TYPE_ICE_BURST || kind == pb.EffectType_EFFECT_TYPE_THUNDER)
}

// validEventRef 校验死亡时允许查询的关联时机。
func validEventRef(p param.Args) bool {
	return validReference(p) && skill.EventType(p.Ref) == skill.EventMarkTransfer
}

// isUnitCondition 限定出手和积攒附加条件只能读取选定目标、持有者与当前队伍的状态。
func isUnitCondition(k skill.ConditionType) bool {
	switch k {
	case skill.ConditionAlways, skill.ConditionAlive, skill.ConditionHPRatio, skill.ConditionSolo, skill.ConditionIsOwner, skill.ConditionHasStatus, skill.ConditionDefenseDown, skill.ConditionSameTeam, skill.ConditionInjured, skill.ConditionSlowed:
		return true
	}
	return false
}

var registry = map[skill.ConditionType]definition{
	// 状态检测（condition/status）
	skill.ConditionHasStatus:      define(status.HasKind{}, validStatusRef),
	skill.ConditionSlowed:         define(status.AttrNegative{Field: status.AttrSpeed}, validNoArgs),
	skill.ConditionDefenseDown:    define(status.AttrNegative{Field: status.AttrDefense}, validNoArgs),
	skill.ConditionPeriodicDamage: define(status.PeriodicDOT{}, validNoArgs, skill.EventBasicStatusHit, skill.EventHealingModifier),
	skill.ConditionControlApplied: define(status.ControlApplied{}, validNoArgs, skill.EventStatusApplied),
	skill.ConditionFullStacks:     define(status.FullStacks{}, validNoArgs, skill.EventHealingModifier, skill.EventAfterEffect, skill.EventBeforeStack),
	skill.ConditionStacks:         define(status.Number{Metric: status.MetricStacks}, validNumber, skill.EventStatusOwnerDied),
	skill.ConditionWoundTicks:     define(status.Number{Metric: status.MetricWoundTicks}, validNumber, skill.EventDeferredTick, skill.EventAfterEffect),
	skill.ConditionCancelled:      define(status.Number{Metric: status.MetricWoundCancelled}, validNumber, skill.EventDirectHealReceived),

	// 单位与生命检测（condition/unit）
	skill.ConditionAlive:          define(unit.Alive{}, validUnitRef),
	skill.ConditionHPRatio:        define(unit.Ratio{Kind: unit.RatioCurrentHP}, validRatio),
	skill.ConditionSnapshotHP:     define(unit.Ratio{Kind: unit.RatioSnapshotHP}, validRatio, skill.EventTeamDamaged, skill.EventBeforeEffect),
	skill.ConditionDamageRatio:    define(unit.Ratio{Kind: unit.RatioDamageHP}, validRatio, skill.EventBeforeHPLoss),
	skill.ConditionHPCross:        define(unit.HPCross{}, validPercent, skill.EventTeamDamaged),
	skill.ConditionInjured:        define(unit.Injured{}, validNoArgs),
	skill.ConditionInjuredAlly:    define(unit.Injured{AnyAlly: true}, validNoArgs, skill.EventCoreTriggered),
	skill.ConditionSolo:           define(unit.Team{Check: unit.TeamSolo}, validNoArgs),
	skill.ConditionSoloAtEvent:    define(unit.Team{Check: unit.TeamSoloAtEvent}, validNoArgs, skill.EventTeamHealed, skill.EventTeamCritical),
	skill.ConditionIsOwner:        define(unit.Team{Check: unit.TeamIsOwner}, validOtherRef),
	skill.ConditionSameTeam:       define(unit.Team{Check: unit.TeamSameTeam}, validNoArgs),
	skill.ConditionEnemyAvailable: define(unit.Team{Check: unit.TeamEnemyAvailable}, validNoArgs, skill.EventMarkTransfer),

	// 战斗标记与数值检测（condition/combat）
	skill.ConditionAlways:      define(combat.Always{}, validNoArgs),
	skill.ConditionCounter:     define(combat.Flag{Kind: combat.FlagCounter}, validNoArgs, skill.EventBasicHit),
	skill.ConditionCritical:    define(combat.Flag{Kind: combat.FlagCritical}, validNoArgs, skill.EventBasicHit),
	skill.ConditionForced:      define(combat.Flag{Kind: combat.FlagForced}, validNoArgs, skill.EventBasicConfirmed, skill.EventBasicHit),
	skill.ConditionBlocked:     define(combat.Flag{Kind: combat.FlagBlocked}, validNoArgs, skill.EventDirectHitTaken),
	skill.ConditionBroken:      define(combat.Flag{Kind: combat.FlagBroken}, validNoArgs, skill.EventShieldEnd),
	skill.ConditionDispelled:   define(combat.Flag{Kind: combat.FlagDispelled}, validNoArgs, skill.EventBeforeEffect, skill.EventAfterEffect),
	skill.ConditionImmune:      define(combat.Flag{Kind: combat.FlagImmune}, validNoArgs, skill.EventAfterEffect),
	skill.ConditionOnDeath:     define(combat.Flag{Kind: combat.FlagOnDeath}, validNoArgs, skill.EventMarkTransfer),
	skill.ConditionHasHeal:     define(combat.Flag{Kind: combat.FlagHasHeal}, validNoArgs, skill.EventBeforeEffect),
	skill.ConditionAmount:      define(combat.Number{Kind: combat.NumberAmount}, validNumber),
	skill.ConditionDuration:    define(combat.Number{Kind: combat.NumberDuration}, validNumber, skill.EventStatusOwnerDied),
	skill.ConditionCount:       define(combat.Number{Kind: combat.NumberCount}, validNumber),
	skill.ConditionTargetCount: define(combat.Number{Kind: combat.NumberTargetCount}, validNumber, skill.EventDOTTick),

	// 运行时技能/冷却/积攒检测（condition/runtime）
	skill.ConditionReady:         define(runtime.Ready{}, validNoArgs),
	skill.ConditionHasSource:     define(runtime.HasSource{}, validNoArgs, skill.EventBasicStatusHit),
	skill.ConditionOtherCooldown: define(runtime.OtherCooldown{}, validNoArgs, skill.EventActiveCast),
	skill.ConditionLinked:        define(runtime.Linked{}, validEventRef, skill.EventStatusOwnerDied),
	skill.ConditionHasCore:       define(runtime.CoreCheck{}, validCoreRef, skill.EventAllyCoreTriggered),
	skill.ConditionChargeRoom:    define(runtime.CoreCheck{RequireRoom: true}, validCoreRef, skill.EventAllyCoreTriggered),

	// 窗口、保护期、配对与印记检测（condition/window）
	skill.ConditionWindow:       define(window.Within{}, validNoArgs, skill.EventCoreFinished),
	skill.ConditionTargetWindow: define(window.Within{ByTarget: true}, validNoArgs, skill.EventBasicFollowup),
	skill.ConditionProtection:   define(window.NotProtected{}, validPositive, skill.EventTeamDamaged),
	skill.ConditionCastPair:     define(window.CastPair{}, validPositive, skill.EventTeamCast),
	skill.ConditionMarked:       define(window.Mark{Check: window.MarkExists}, validNoArgs, skill.EventMarkRecord, skill.EventStatusExpired, skill.EventStatusOwnerDied),
	skill.ConditionMarkHits:     define(window.Mark{Check: window.MarkOwnHits}, validNumber, skill.EventMarkAccumulated),
	skill.ConditionContributors: define(window.Mark{Check: window.MarkContributors}, validNumber, skill.EventMarkAccumulated),
}
