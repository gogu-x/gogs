package effect

import (
	"slices"
	"strings"

	"github.com/gogu-x/gogs/battle/battle/internal/skill"
)

// phaseSchema 声明处理器可读取的参数及需要的结算上下文，防止错误挂接导致越界或空引用。
type phaseSchema struct {
	keys   string
	events []skill.EventType
}

// schema 指定效果可用的参数和一个或多个同步时机。
func schema(keys string, events ...skill.EventType) phaseSchema {
	return phaseSchema{keys: keys, events: events}
}

var phaseSchemas = map[skill.EffectType]phaseSchema{
	skill.EffectBreakLine:     schema("defense,duration_ms", skill.EventBasicHit),
	skill.EffectPartnerShot:   schema("coefficient", skill.EventBasicFollowup),
	skill.EffectHeartGuard:    schema("hp_ratio,duration_ms", skill.EventWindupLocked, skill.EventTeamDamaged),
	skill.EffectPulse:         schema("attack,speed,duration_ms", skill.EventTeamHealed, skill.EventActionHit),
	skill.EffectDoubleEdge:    schema("", skill.EventBeforeBasicDamage, skill.EventBasicConfirmed, skill.EventBasicHit),
	skill.EffectWatch:         schema("hp_ratio", skill.EventDirectHitTaken),
	skill.EffectSpring:        schema("coefficient", skill.EventActionHit),
	skill.EffectIgnite:        schema("targets,tick_ratio,seconds", skill.EventActiveHit),
	skill.EffectRescue:        schema("coefficient", skill.EventTeamDamaged),
	skill.EffectNectar:        schema("coefficient", skill.EventTeamCritical),
	skill.EffectDeferWound:    schema("defer_ratio,seconds,hp_cap", skill.EventBeforeHPLoss, skill.EventDeferredTick),
	skill.EffectSeal:          schema("silence_ms", skill.EventActiveHit),
	skill.EffectPoison:        schema("stacks,tick_ratio,seconds", skill.EventBasicFinish),
	skill.EffectMoon:          schema("first_ratio,second_ratio,third_ratio", skill.EventBasicFollowup),
	skill.EffectEvade:         schema("speed,duration_ms", skill.EventStatusApplied),
	skill.EffectHarmony:       schema("coefficient", skill.EventTeamCast),
	skill.EffectInsight:       schema("reduction_ms", skill.EventActiveCast),
	skill.EffectAbyss:         schema("duration_ms,record_ratio,attack_cap", skill.EventFirstBasicDamage, skill.EventMarkRecord, skill.EventStatusExpired, skill.EventStatusOwnerDied),
	skill.EffectRend:          schema("defense,duration_ms", skill.EventBeforeEffect),
	skill.EffectClearPath:     schema("targets", skill.EventAfterEffect),
	skill.EffectPierce:        schema("coefficient", skill.EventBeforeEffect),
	skill.EffectScatter:       schema("targets,coefficient", skill.EventAfterEffect),
	skill.EffectRampart:       schema("hp_ratio,duration_ms", skill.EventBeforeEffect),
	skill.EffectReflectShield: schema("absorb_ratio,attack_cap", skill.EventShieldEnd),
	skill.EffectChargeStrike:  schema("coefficient", skill.EventAfterEffect),
	skill.EffectPack:          schema("speed,duration_ms,solo_speed", skill.EventAfterEffect),
	skill.EffectBloodBlade:    schema("coefficient,hp_cap", skill.EventAfterEffect),
	skill.EffectReturnDragon:  schema("heal_ratio,duration_ms", skill.EventAfterEffect),
	skill.EffectLotus:         schema("coefficient", skill.EventBeforeEffect),
	skill.EffectPetals:        schema("targets,tick_ratio,seconds", skill.EventAfterEffect),
	skill.EffectSpread:        schema("targets", skill.EventStatusOwnerDied),
	skill.EffectDetonate:      schema("coefficient", skill.EventBasicStatusHit),
	skill.EffectRestore:       schema("hp_ratio", skill.EventBeforeEffect),
	skill.EffectMutual:        schema("other_ratio,same_ratio", skill.EventAfterEffect),
	skill.EffectOverflow:      schema("overflow_ratio,hp_cap,duration_ms", skill.EventHealOverflow),
	skill.EffectAvert:         schema("cancel_ratio", skill.EventDirectHealReceived),
	skill.EffectChime:         schema("deferred_ratio,attack_cap", skill.EventAfterEffect),
	skill.EffectCurse:         schema("silence_ms", skill.EventBeforeEffect),
	skill.EffectMarrow:        schema("reduction_ratio", skill.EventHealingModifier, skill.EventAfterEffect),
	skill.EffectVenomBurst:    schema("coefficient", skill.EventBeforeStack),
	skill.EffectCrescent:      schema("multiplier", skill.EventBeforeEffect),
	skill.EffectFeather:       schema("hp_ratio,duration_ms", skill.EventAfterEffect),
	skill.EffectBattleSong:    schema("coefficient,duration_ms", skill.EventAfterEffect),
	skill.EffectRotation:      schema("reduction_ms", skill.EventBeforeEffect),
	skill.EffectShift:         schema("reduction_ms,solo_ms", skill.EventShareCooldown),
	skill.EffectDevour:        schema("bonus_ratio", skill.EventMarkTransfer),
	skill.EffectRupture:       schema("attack_cap", skill.EventMarkAccumulated),
	skill.EffectSplit:         schema("heal_ratio", skill.EventFirstDirectHeal),
	skill.EffectCleanse:       schema("", skill.EventDirectHeal),
	skill.EffectGift:          schema("heal_ratio,duration_ms,attack_cap", skill.EventDirectHeal),
	skill.EffectMelt:          schema("coefficient", skill.EventCoreTriggered),
	skill.EffectDrawThunder:   schema("gain", skill.EventAllyCoreTriggered),
	skill.EffectSpringThunder: schema("targets,coefficient", skill.EventCoreFinished),
	skill.EffectRegulate:      schema("tick_ratio,seconds", skill.EventActiveCast),
	skill.EffectReplyShield:   schema("duration_ms,coefficient", skill.EventShieldEnd),
	skill.EffectBrotherhood:   schema("hp_ratio,duration_ms", skill.EventTeamDamaged),
	skill.EffectOpenWindow:    schema("window_ms,scope", skill.EventAllyBasicHit, skill.EventAllyCoreTriggered),
}

// ValidPhase 校验效果读取的参数布局和上下文；来源、优先级和实际订阅由触发表指定。
func ValidPhase(kind skill.EffectType, keys string, timing skill.EventType, n int) bool {
	spec, ok := phaseSchemas[kind]
	if !ok || keys != spec.keys || !slices.Contains(spec.events, timing) {
		return false
	}
	return keys == "" && n == 0 || keys != "" && n == strings.Count(keys, ",")+1
}
