package skill

import pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"

// Unit 是跨模块传递的可比较单位引用，由 engine 内的单位指针实现。
type Unit interface {
	Alive() bool
	HP() int64
	MaxHP() int64
	SameTeam(other Unit) bool
	MatchStatus(match func(pb.StatusType, AttributeModifier) bool) bool
	HasAura(id int32) bool
}

// AuraInfo 提供被动光环/印记的可读写状态视图。
type AuraInfo struct {
	Value     int64 // 护盾余额、附伤数值或剩余暂缓量。
	Count     int64 // 状态层数或剩余可用次数。
	MaxStacks int64 // 可叠层状态的层数上限，0 表示不可叠层。
	Next      int64 // 下次周期时间。
	Wound     *DeferredDamage
	State     AuraState
	PerSource bool // 各施加者独立持有同名状态，刷新时仅替换自己的实例。
}

// CurrentMark 获取本次状态或关联分支正在处理的归墟印记。
func CurrentMark(aura *AuraInfo) *MarkRecord {
	if aura == nil {
		return nil
	}
	record, _ := aura.State.(*MarkRecord)
	return record
}

// Term 对独立条件的判定结果按需取反。
type Term[C any] struct {
	Match  func(*C) bool
	Negate bool
}

// Groups 同组条件全部满足才通过，组间任一组满足即通过。
type Groups[C any] [][]Term[C]

// Match 返回首个命中组的下标，未命中返回 -1，无附加条件按第 0 组通过。
func (g Groups[C]) Match(c *C) int {
	if len(g) == 0 {
		return 0
	}
next:
	for i, terms := range g {
		for _, term := range terms {
			if term.Match(c) == term.Negate {
				continue next
			}
		}
		return i
	}
	return -1
}

// Context 是触发、条件检测与效果执行共用的单次结算上下文接口，由 engine 实现。
type Context interface {
	// 身份与基础字段读取
	OwnerUnit() Unit
	TargetUnit() Unit
	SetTargetUnit(u Unit)
	ActorUnit() Unit
	SkillID() int32
	Params() []int64
	ActionCfg() *ActionConfig
	EventSnap() EventContext
	CurrentStage() PassiveStage
	IsApplied() bool
	SetApplied(v bool)

	// 结算数值与标记读写
	GetAmount() int64
	SetAmount(v int64)
	GetDuration() int64
	SetDuration(v int64)
	GetHP() int64
	IsCounter() bool
	IsBlocked() bool
	IsBroken() bool
	IsSoloAtEvent() bool
	GetSourceID() int32
	HitTargets() []Unit
	CurrentSkillID() string
	SkillHasHeal() bool
	HealScalePtr() *int64
	IsDispelled() bool
	SetDispelled(v bool)
	IsImmune() bool
	SetImmune(v bool)
	CurrentAura() *AuraInfo
	SetAura(a *AuraInfo)

	// 只读查询
	Ready() bool
	Has(id int32) bool
	Extra() int64
	Solo() bool
	Now() int64
	Deadline(duration int64) int64
	AttackPower() int64
	Count() int64
	TargetCount() int64
	FirstHit() bool
	Critical() bool
	Forced() bool
	Sources() []int32
	Linked(event EventType) int32
	Allies(exclude Unit) []Unit
	Enemies(exclude Unit, low bool) []Unit
	Lowest(exclude Unit) Unit
	Injured(limit int64) []Unit
	LongestCooldown(target Unit, except string) (string, int64)
	Charge(kind pb.EffectType) (current, threshold int64)
	ControlApplied() bool
	ControlImmune() bool
	EventStatus() (kind pb.StatusType, expires, interval int64)
	StatusValue(target Unit) int64
	OwnAura() *AuraInfo

	// 窗口、保护期与施法配对状态
	OpenWindow(duration int64, byTarget bool)
	WithinWindow(byTarget bool) bool
	CloseWindow(byTarget bool)
	Protected() bool
	Protect(duration int64)
	FindCastPartner() int
	RecordCast(window int64, matched bool)

	// 状态与效果执行
	AdvanceCounter(kind CounterType, ok bool)
	Commit()
	Emit(event EventType) int32
	Notice(target Unit)
	NoticeAs(target Unit, id int32)
	Buff(target Unit, duration int64, mod AttributeModifier)
	BuffAs(target Unit, id int32, duration int64, mod AttributeModifier)
	Shield(target Unit, amount, duration int64)
	Attack(target Unit, coef int64, crit bool)
	Base(target Unit, coef int64) int64
	Hurt(target Unit, amount int64)
	Heal(target Unit, amount int64, direct bool) int64
	HealingAmount(target Unit, raw int64) int64
	GroupHeal(targets []Unit, amount int64) bool
	Hot(target Unit, amount, seconds int64)
	Clean(target Unit) bool
	ForceCritical()
	ConfirmHit()
	Shorten(target Unit, skillID string, duration int64)
	AddSkillCharge(id int32, gain int64, extraChance int32)
	AddCharge(kind pb.EffectType, amount int64)
	DeferDamage(amount, ticks int64)
	PeriodicDamage(amount int64)
	RemoveAura()
	RemoveControl()
	Dispel() bool
	Silence(duration int64)
	GrantBonus(target Unit, duration int64, kind StatusBonus, value int64)
	ReserveHit(target Unit, duration int64, kind StatusBonus, value int64, priority int, dispelWith int32)
	ApplyAura(target Unit, a *AuraInfo, duration int64, kind pb.StatusType)
	TransferAura(target Unit, a AuraInfo)

	// 核心与通用事件效果派发
	StepBonusDamagePermille() int64
	StepHealCoefficientPermille() int64
	StepBonusChargeGain() int64
	StepExtraChancePermille() int32
	StepDamageCoefficientPermille() int64
	StepReportType() pb.EffectType
	StepTargetRule() pb.TargetRule
	StepHasStatus() bool
	ApplyStepStatus()
	ApplyStepDamage(kind pb.EffectType, crit bool)
	ApplyStepHealSelf()
	ApplyStepDirect(useEventAmount, useMaxHP bool)
}

// PhaseCondition 负责同步事件的条件判定与延后提交。
type PhaseCondition struct {
	CooldownMS int64
	Match      func(Context) bool
	OnApplied  func(Context)
}

// Effect 是所有上层技能效果行为包的统一行为接口。
type Effect interface {
	Apply(c Context)
}

// Handler 是统一的效果执行函数签名。
type Handler func(Context)

// Action 是通用参数化效果接口：Check 校验配置，Apply 对单个目标生效。
type Action interface {
	Check(cfg *ActionConfig) error
	Apply(c Context, target Unit)
}
