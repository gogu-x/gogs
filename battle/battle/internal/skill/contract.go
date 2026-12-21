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
	ExtraChance(permille int32) int64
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
	BuffCharge(buffID int32) (current, threshold int64)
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
	AddBuffCharge(buffID int32, gain int64, extraChance int32)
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

	// 通用事件与直出步骤派发
	StepHasStatus() bool
	ApplyStepStatus()
	ApplyStepDamage(coef int64)
	ApplyStepHealSelf(coef int64)
	ApplyStepDirect(useEventAmount, useMaxHP bool)
}

// PhaseCondition 负责同步事件的条件判定与延后提交。
type PhaseCondition struct {
	CooldownMS int64
	Match      func(Context) bool
	OnApplied  func(Context)
}

// Handler 是直出事件的效果执行函数签名。
type Handler func(Context)

// Action 是所有非直出效果（5~51：核心联动与同步阶段动作）的统一接口：
// Check 在编译期校验触发时机、目标规则与参数；Apply 对单个目标或上下文执行效果。
type Action interface {
	Check(timing EventType, targetRule pb.TargetRule, cfg *ActionConfig) error
	Apply(c Context, target Unit)
}

// ContextAction 是可选扩展接口：需要自选多目标、修改上下文数值或在目标阵亡阶段执行的 Action 实现此接口，
// 返回 true 时引擎不按 target_rule 遍历存活单位，而是直接以当前目标调用一次 Apply(c, c.TargetUnit())。
type ContextAction interface {
	Action
	SelfTargeted() bool
}

// CoreAction 是可选扩展接口：挂接在核心前后联动时机（15/16）、按需携带预设状态与来源数量校验的 Action 实现此接口。
type CoreAction interface {
	Action
	NeedsStatus() bool
	MinSources() int
}
