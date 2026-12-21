package skill

// EventType 对应 BattleSkillTriggerCfg.event_type。编号写入配置表，新增时只能分配新编号。
type EventType int32

const (
	EventNone EventType = 0 // 未指定，不能用于触发表。

	EventBasicCommand  EventType = 1 // 发出普攻指令。
	EventActiveCommand EventType = 2 // 发出主动技能指令。
	EventBasicHit      EventType = 3 // 普攻首次有效命中。
	EventActiveHit     EventType = 4 // 主动技能命中。
	EventActiveCast    EventType = 5 // 自己释放主动技能后。
	EventTeamCast      EventType = 6 // 己方成员释放主动技能后。

	EventAfterDamage      EventType = 7  // 实际受到伤害后。
	EventAfterHeal        EventType = 8  // 实际恢复生命后。
	EventAfterAttack      EventType = 9  // 有效攻击结算后。
	EventAfterCritical    EventType = 10 // 暴击造成伤害后。
	EventAfterDeath       EventType = 11 // 生命降至零时。
	EventAfterStatus      EventType = 12 // 状态施加或刷新后的通用事件。
	EventAfterCoreTrigger EventType = 13 // 核心触发后的通用事件。

	EventAttackFinished   EventType = 14 // 行动完成后按命中人数积攒。
	EventBeforeCoreDamage EventType = 15 // 核心对单个目标结算伤害前。
	EventAfterCore        EventType = 16 // 核心对全部目标结算后。

	EventActionHit         EventType = 17 // 本次行动存在有效命中。
	EventAllyBasicHit      EventType = 18 // 其他友方普攻命中。
	EventBasicFollowup     EventType = 19 // 普攻追击时。
	EventBasicStatusHit    EventType = 20 // 普攻命中后检查目标状态。
	EventBasicFinish       EventType = 21 // 普攻联动结束前。
	EventBeforeBasicDamage EventType = 22 // 普攻扣血前修正伤害。
	EventBasicConfirmed    EventType = 23 // 普攻首段实际扣血确认。
	EventFirstBasicDamage  EventType = 24 // 首段普攻伤害确认后。
	EventWindupLocked      EventType = 25 // 重击锁定目标。
	EventAllyBlock         EventType = 26 // 其他友方格挡成功。
	EventDirectHitTaken    EventType = 27 // 受到直接命中。
	EventBeforeHPLoss      EventType = 28 // 护盾吸收后扣血前。
	EventTeamDamaged       EventType = 29 // 己方成员受伤。
	EventTeamHealed        EventType = 30 // 己方成员恢复生命。
	EventTeamCritical      EventType = 31 // 己方成员造成暴击。

	EventDirectHeal         EventType = 32 // 每个实际受到直接治疗的目标。
	EventFirstDirectHeal    EventType = 33 // 本次直接治疗的首选联动。
	EventDirectHealReceived EventType = 34 // 本人直接受疗后检查状态。
	EventHealOverflow       EventType = 35 // 溢出治疗联动。
	EventHealingModifier    EventType = 36 // 结算受疗修正。

	EventStatusApplied   EventType = 37 // 受方同步响应状态施加或刷新。
	EventStatusExpired   EventType = 38 // 状态到期。
	EventStatusOwnerDied EventType = 39 // 状态所在单位死亡。
	EventShieldEnd       EventType = 40 // 护盾到期或破裂。
	EventDOTTick         EventType = 41 // 持续伤害周期结算。
	EventDeferredTick    EventType = 42 // 暂缓伤害周期结算。

	EventBeforeEffect    EventType = 43 // 主效果执行前。
	EventAfterEffect     EventType = 44 // 主效果执行后。
	EventBeforeStack     EventType = 45 // 状态叠层前。
	EventShareCooldown   EventType = 46 // 冷却共享联动。
	EventMarkRecord      EventType = 47 // 印记记录伤害。
	EventMarkAccumulated EventType = 48 // 印记完成本次累计。
	EventMarkTransfer    EventType = 49 // 印记转移。

	EventCoreTriggered     EventType = 50 // 本人核心触发。
	EventAllyCoreTriggered EventType = 51 // 其他友方核心触发。
	EventCoreFinished      EventType = 52 // 本人核心联动结束。
)

// Valid 判断触发表中的编号是否对应已定义的时机。
func (t EventType) Valid() bool { return t >= EventBasicCommand && t <= EventCoreFinished }

// ConditionType 对应 BattleSkillConditionCfg.condition_type，配置编号固定，新增值不能复用已有编号。
type ConditionType int32

const (
	ConditionNone           ConditionType = 0  // 未指定。
	ConditionAlways         ConditionType = 1  // 无附加条件。
	ConditionReady          ConditionType = 2  // 持有者存活且冷却结束。
	ConditionCharge         ConditionType = 3  // 按命中次数积攒。
	ConditionEvery          ConditionType = 4  // 每达到指定次数。
	ConditionChance         ConditionType = 5  // 按千分比概率判定。
	ConditionComboWindow    ConditionType = 7  // 在指定时间内完成组合。
	ConditionAlive          ConditionType = 53 // 单位存活。
	ConditionHPRatio        ConditionType = 54 // 当前生命千分比。
	ConditionSolo           ConditionType = 55 // 单人战斗。
	ConditionIsOwner        ConditionType = 56 // 单位是持有者。
	ConditionHasStatus      ConditionType = 57 // 目标有指定状态。
	ConditionDefenseDown    ConditionType = 58 // 目标防御降低。
	ConditionSameTeam       ConditionType = 59 // 发起者与持有者同阵营。
	ConditionInjured        ConditionType = 60 // 目标受伤。
	ConditionCounter        ConditionType = 61 // 反击。
	ConditionCount          ConditionType = 62 // 本技能计数。
	ConditionTargetWindow   ConditionType = 63 // 目标配合窗口内。
	ConditionHPCross        ConditionType = 64 // 生命跌破阈值。
	ConditionSoloAtEvent    ConditionType = 65 // 事件发生时单人。
	ConditionForced         ConditionType = 66 // 已使用强制暴击。
	ConditionBlocked        ConditionType = 67 // 已格挡。
	ConditionSnapshotHP     ConditionType = 68 // 受击后生命千分比。
	ConditionProtection     ConditionType = 69 // 共享保护期已结束。
	ConditionDamageRatio    ConditionType = 70 // 本次伤害占最大生命千分比。
	ConditionWoundTicks     ConditionType = 71 // 暂缓剩余次数。
	ConditionControlApplied ConditionType = 72 // 新增控制。
	ConditionCastPair       ConditionType = 73 // 窗口内不同技能配对。
	ConditionOtherCooldown  ConditionType = 74 // 其他主动技能冷却中。
	ConditionMarked         ConditionType = 75 // 存在印记。
	ConditionLinked         ConditionType = 76 // 已绑定指定联动。
	ConditionAmount         ConditionType = 77 // 本次结算值。
	ConditionDuration       ConditionType = 78 // 状态剩余时间。
	ConditionStacks         ConditionType = 79 // 状态层数。
	ConditionPeriodicDamage ConditionType = 80 // 来源为周期伤害。
	ConditionHasSource      ConditionType = 81 // 持有来源技能。
	ConditionCancelled      ConditionType = 82 // 已抵消次数。
	ConditionDispelled      ConditionType = 83 // 驱散成功。
	ConditionImmune         ConditionType = 84 // 目标免控。
	ConditionFullStacks     ConditionType = 85 // 来源状态满层。
	ConditionHasHeal        ConditionType = 86 // 施法含治疗。
	ConditionOnDeath        ConditionType = 87 // 死亡阶段。
	ConditionEnemyAvailable ConditionType = 88 // 有存活敌人。
	ConditionMarkHits       ConditionType = 89 // 印记自身命中次数。
	ConditionContributors   ConditionType = 90 // 印记不同命中者数。
	ConditionInjuredAlly    ConditionType = 91 // 存在受伤友方。
	ConditionChargeRoom     ConditionType = 92 // 核心积攒未满。
	ConditionHasCore        ConditionType = 93 // 携带指定核心。
	ConditionWindow         ConditionType = 94 // 时间窗口内。
	ConditionTargetCount    ConditionType = 95 // 当前目标计数。
	ConditionBroken         ConditionType = 96 // 护盾被击破。
	ConditionSlowed         ConditionType = 97 // 目标被减速。
	ConditionCritical       ConditionType = 98 // 本次普攻暴击。
)

// Compare 指定数值条件的比较运算。
type Compare int32

const (
	CompareNone     Compare = 0
	CompareEqual    Compare = 1
	CompareNotEqual Compare = 2
	CompareLess     Compare = 3
	CompareAtLeast  Compare = 4
	CompareGreater  Compare = 5
	CompareAtMost   Compare = 6
)

// ConditionScope 指定条件组用于计数筛选或触发判定。
type ConditionScope int32

const (
	ScopeTrigger ConditionScope = 0
	ScopeCounter ConditionScope = 1
)

// CounterType 指定通过计数筛选后如何更新技能状态。
type CounterType int32

const (
	CounterNone       CounterType = 0
	CounterTotal      CounterType = 1 // 累计符合条件的事件。
	CounterSameTarget CounterType = 2 // 更换目标时重新累计。
	CounterStreak     CounterType = 3 // 筛选失败即清零。
	CounterPerTarget  CounterType = 4 // 逐目标独立累计。
)

// EffectType 对应 BattleSkillEffectCfg.effect_type，配置编号固定，新增值不能复用已有编号。
type EffectType int32

const (
	EffectNone   EffectType = 0 // 未指定。
	EffectDamage EffectType = 1 // 直接伤害。
	EffectHeal   EffectType = 2 // 直接治疗。
	EffectStatus EffectType = 3 // 施加状态。

	// 积攒 Buff 联动动作（统一实现 skill.Action，挂接在积攒 Buff 触发前后）。
	EffectCoreApplyStatus     EffectType = 4 // 积攒 Buff 结算后施加预设状态。
	EffectCoreBonusDamage     EffectType = 5 // 积攒 Buff 伤害前置追加系数，参数 coefficient。
	EffectCoreExtraDamage     EffectType = 6 // 积攒 Buff 结算后追加伤害，参数 coefficient。
	EffectCoreHealAndStatus   EffectType = 7 // 积攒 Buff 结算后自身治疗并施加预设状态，参数 coefficient。
	EffectCoreChargeOther     EffectType = 8 // 积攒 Buff 结算后为来源列表中其他积攒 Buff 补充层数，参数 gain，可选 extra_chance。
	EffectCoreDamageAndStatus EffectType = 9 // 积攒 Buff 结算后造成伤害并施加预设状态，参数 coefficient。

	// 同步阶段通用与机制效果：统一实现 skill.Action，作用对象由 target_rule 或动作自身选取，数值从 params 按参数名读取。
	EffectAttackChange        EffectType = 10 // 攻击增减，参数 value,duration_ms，可选 emit_before,emit_after。
	EffectDefenseChange       EffectType = 11 // 防御增减，参数 value,duration_ms，可选 emit_before,emit_after。
	EffectSpeedChange         EffectType = 12 // 速度增减，参数 value,duration_ms，可选 self_value,remove_control,emit_before,emit_after。
	EffectMultiAttr           EffectType = 13 // 同源复合属性增益（作用于持有者并保留当前目标），参数 duration_ms，可选 attack,defense,speed,emit_after。
	EffectSpreadDefenseDebuff EffectType = 14 // 扩散同源减防，参数 targets，可选 extra_chance。

	EffectHealingBonus     EffectType = 15 // 受疗加成，参数 value,duration_ms。
	EffectBasicDamageBonus EffectType = 16 // 普攻增伤，参数 value,duration_ms。
	EffectDamageReduction  EffectType = 17 // 直接减伤，参数 value,duration_ms。
	EffectControlImmunity  EffectType = 18 // 控制免疫，参数 duration_ms。
	EffectReserveHit       EffectType = 19 // 保留下一次普攻/技能附伤，参数 kind,priority,value，可选 duration_ms,scale_event,attack_cap,keep_max,dispel_with_src。

	EffectExtraAttack    EffectType = 20 // 追加攻击，参数 coefficient,crit，可选 emit_before,emit_after。
	EffectSplashAttack   EffectType = 21 // 除主目标外溅射追击，参数 targets,coefficient，可选 crit。
	EffectBounceAttack   EffectType = 22 // 多段递减弹射攻击，参数 first_ratio,second_ratio,third_ratio。
	EffectForceCritPhase EffectType = 23 // 普攻强制暴击三阶段钩子，无参。
	EffectAddBuffCharge  EffectType = 24 // 为指定效果 Buff 补充积攒层数，参数 buff_id,gain。

	EffectDirectHeal EffectType = 25 // 单体直接治疗，参数 ratio，可选 basis,target_mode,direct,emit_before,before_coeff,emit_after,after_mode,emit_overflow,apply_on_healed,hp_cap,same_ratio。
	EffectGroupHeal  EffectType = 26 // 群体治疗，参数 ratio，可选 targets,paired,apply_on_healed,emit_after_each。
	EffectApplyHOT   EffectType = 27 // 持续治疗 HOT，参数 tick_ratio,seconds，可选 targets,basis。

	EffectGrantShield     EffectType = 28 // 施加护盾，参数 ratio,duration_ms，可选 from_event,hp_cap,emit_before。
	EffectReflectDamage   EffectType = 29 // 护盾吸收反伤，参数 absorb_ratio,attack_cap。
	EffectCleanseOrShield EffectType = 30 // 优先解控一名队友，否则自身加盾，参数 hp_ratio,duration_ms。

	EffectOverrideContext    EffectType = 31 // 前置覆盖上下文数值/时长，可选 amount,duration_ms。
	EffectScaleContextAmount EffectType = 32 // 前置按千分比缩放上下文数值，参数 multiplier。
	EffectAddContextByHP     EffectType = 33 // 前置叠加目标最大生命千分比到上下文数值，参数 hp_ratio。

	EffectCleanse         EffectType = 34 // 解除目标控制状态，可选 apply_flag,notice。
	EffectApplyBurn       EffectType = 35 // 对命中前 N 名敌人施加灼烧 DOT，参数 targets,tick_ratio,seconds。
	EffectStackPoison     EffectType = 36 // 叠加同源毒层数 DOT，参数 stacks,tick_ratio,seconds。
	EffectBurstPoison     EffectType = 37 // 消耗满层毒并立刻追击，参数 coefficient。
	EffectDetonateBurn    EffectType = 38 // 结清灼烧剩余跳伤并追加伤害，参数 coefficient。
	EffectSpreadAura      EffectType = 39 // 目标阵亡时保留节奏转移持续状态，参数 targets，可选 extra_chance。
	EffectDispelOrSilence EffectType = 40 // 先驱散增益，无增益或联动时施加沉默，参数 silence_ms。
	EffectModifyHealScale EffectType = 41 // 受疗修正阶段扣减目标受疗系数，参数 reduction_ratio。

	EffectDeferWound  EffectType = 42 // 暂缓伤害登记与周期均摊扣血，参数 defer_ratio,seconds,hp_cap。
	EffectCancelWound EffectType = 43 // 受直接治疗时抵消暂缓伤害余额，参数 cancel_ratio。
	EffectChimeWound  EffectType = 44 // 暂缓结清时按原始暂缓总量对全体敌方造成伤害，参数 deferred_ratio,attack_cap。

	EffectShortenCooldown EffectType = 45 // 缩短持有者剩余冷却最长的主动技能，参数 reduction_ms。
	EffectShareCooldown   EffectType = 46 // 组队缩短队友最长冷却技能，单人叠加自身减冷却，参数 reduction_ms,solo_ms。

	EffectOpenWindow     EffectType = 47 // 登记配合窗口，参数 window_ms,scope。
	EffectMark           EffectType = 48 // 归墟印记建标、记账与到期/阵亡结算，参数 duration_ms,record_ratio,attack_cap。
	EffectUpgradeMarkCap EffectType = 49 // 锁定抬高印记结算攻击上限，参数 attack_cap。
	EffectTransferMark   EffectType = 50 // 印记目标提前死亡时转移到低血敌人并增伤，参数 bonus_ratio。
)

// CooldownPolicy 对应 BattleSkillTriggerCfg.cooldown_policy，配置编号固定，新增值不能复用已有编号。
type CooldownPolicy int32

const (
	CooldownNone    CooldownPolicy = 0 // 未指定。
	CooldownCast    CooldownPolicy = 1 // 出手时启动冷却。
	CooldownMatch   CooldownPolicy = 2 // 条件满足时消耗机会。
	CooldownApplied CooldownPolicy = 3 // 效果实际生效后消耗机会。
	CooldownWindow  CooldownPolicy = 4 // 效果生效后消耗机会并关闭窗口。
	CooldownAlways  CooldownPolicy = 5 // 无冷却限制。
)

// ParamKey 对应 BattleSkillEffectCfg.param_keys 中的具名参数键。
type ParamKey string

const (
	// 通用数值、时长与属性
	ParamValue         ParamKey = "value"          // 通用数值或千分比（属性增减时负为降低）。
	ParamAmount        ParamKey = "amount"         // 前置覆盖的上下文结算数值（可正可负）。
	ParamDurationMS    ParamKey = "duration_ms"    // 持续或保留时长（毫秒）。
	ParamSeconds       ParamKey = "seconds"        // 持续跳伤或持续治疗的秒数。
	ParamAttack        ParamKey = "attack"         // 攻击力增减值（负为降低）。
	ParamDefense       ParamKey = "defense"        // 防御力增减值（负为降低）。
	ParamSpeed         ParamKey = "speed"          // 速度增减值（负为降低）。
	ParamSelfValue     ParamKey = "self_value"     // 目标为持有者自身时改用的替代增减值。
	ParamRemoveControl ParamKey = "remove_control" // 是否先移除本次施加的控制状态，1 启用、0 关闭。

	// 联动与目标数量
	ParamEmitBefore    ParamKey = "emit_before"     // 执行前是否派发 EventBeforeEffect 前置联动，1 启用、0 关闭。
	ParamEmitAfter     ParamKey = "emit_after"      // 执行后是否派发 EventAfterEffect 后置联动，1 启用、0 关闭。
	ParamEmitAfterEach ParamKey = "emit_after_each" // 群疗后是否逐目标派发 EventAfterEffect，1 启用、0 关闭。
	ParamEmitOverflow  ParamKey = "emit_overflow"   // 治疗后是否将溢出量派发 EventHealOverflow，1 启用、0 关闭。
	ParamTargets       ParamKey = "targets"         // 选取或波及的目标数量上限。
	ParamExtraChance   ParamKey = "extra_chance"    // 额外增加 1 个目标的概率（千分比，0 至 1000）。

	// 伤害、追击、弹射与核心充能
	ParamCoefficient ParamKey = "coefficient"  // 攻防差伤害系数（千分比）。
	ParamCrit        ParamKey = "crit"         // 追加攻击是否允许暴击，1 可暴击、0 不可暴击。
	ParamFirstRatio  ParamKey = "first_ratio"  // 弹射第 1 段伤害系数（千分比）。
	ParamSecondRatio ParamKey = "second_ratio" // 弹射第 2 段伤害系数（千分比）。
	ParamThirdRatio  ParamKey = "third_ratio"  // 弹射第 3 段伤害系数（千分比）。
	ParamBuffID      ParamKey = "buff_id"      // 目标效果 Buff 编号（如 1001 冰爆、1002 天雷，支持任意积攒型 Buff）。
	ParamGain        ParamKey = "gain"         // 为效果 Buff 补充的积攒层数。

	// 保留附伤
	ParamKind          ParamKey = "kind"            // 保留附伤类型：1 普攻追击、2 普攻固伤、3 主动技能追击。
	ParamPriority      ParamKey = "priority"        // 同次出手多个保留附伤的结算优先级（正整数）。
	ParamScaleEvent    ParamKey = "scale_event"     // 是否按上游事件 Amount 乘以 value‰ 计算附伤值，1 启用、0 关闭。
	ParamAttackCap     ParamKey = "attack_cap"      // 伤害或附伤的攻击力上限系数（持有者攻击力千分比）。
	ParamKeepMax       ParamKey = "keep_max"        // 刷新同源附伤时是否与已有数值取较大值，1 启用、0 关闭。
	ParamDispelWithSrc ParamKey = "dispel_with_src" // 来源增益被驱散时是否一并移除该附伤，1 启用、0 关闭。

	// 治疗、持续治疗与护盾
	ParamRatio         ParamKey = "ratio"           // 治疗或护盾的基础比例系数（千分比）。
	ParamBasis         ParamKey = "basis"           // 计算基数：0 持有者攻击力、1 持有者最大生命、2 上游事件结算值。
	ParamTargetMode    ParamKey = "target_mode"     // 单疗选人模式：0 当前目标、1 最低血友方、2 他方最低血受伤友方、3 自身、4 事件发起者。
	ParamDirect        ParamKey = "direct"          // 是否作为直接治疗事件参与下游联动，1 是、0 否。
	ParamBeforeCoeff   ParamKey = "before_coeff"    // 前置联动阶段是否传递系数而非最终治疗量，1 传系数、0 传治疗量。
	ParamAfterMode     ParamKey = "after_mode"      // 后置联动前写入 Amount 的值：0 不改、1 治疗前攻击力、2 实际回血量。
	ParamApplyOnHealed ParamKey = "apply_on_healed" // 是否仅在实际回血大于 0 时标记 Applied 消耗冷却，1 是、0 否。
	ParamHPCap         ParamKey = "hp_cap"          // 治疗、护盾或暂缓伤害的最大生命上限系数（千分比）。
	ParamSameRatio     ParamKey = "same_ratio"      // 事件发起者与当前目标为同一人时改用的治疗比例（千分比）。
	ParamPaired        ParamKey = "paired"          // 群疗是否治疗事件发起者与当前目标配对双人，1 是、0 否。
	ParamTickRatio     ParamKey = "tick_ratio"      // 持续伤害或持续治疗每跳系数（千分比）。
	ParamFromEvent     ParamKey = "from_event"      // 护盾是否按上游事件 Amount（如溢出治疗）转化，1 是、0 按自身最大生命。
	ParamAbsorbRatio   ParamKey = "absorb_ratio"    // 护盾反伤占护盾已吸收伤害的比例（千分比）。
	ParamHPRatio       ParamKey = "hp_ratio"        // 按最大生命千分比计算护盾或叠加治疗量的比例。

	// 前置修正、净化、状态与暂缓
	ParamMultiplier     ParamKey = "multiplier"      // 前置放大或缩小上下文 Amount 的倍率（千分比，2000 即 2 倍）。
	ParamApplyFlag      ParamKey = "apply_flag"      // 净化成功时是否标记 Applied 消耗冷却，1 是、0 否（默认 1）。
	ParamNotice         ParamKey = "notice"          // 净化成功时是否推送触发提示，1 是、0 否（默认 1）。
	ParamStacks         ParamKey = "stacks"          // 叠层持续伤害（如毒）的最大层数上限。
	ParamSilenceMS      ParamKey = "silence_ms"      // 沉默持续时长（毫秒）。
	ParamReductionRatio ParamKey = "reduction_ratio" // 降低目标受疗系数的比例（千分比）。
	ParamDeferRatio     ParamKey = "defer_ratio"     // 单次直接伤害转为暂缓扣除的比例（千分比）。
	ParamCancelRatio    ParamKey = "cancel_ratio"    // 受直接治疗时抵消剩余暂缓伤害的比例（千分比）。
	ParamDeferredRatio  ParamKey = "deferred_ratio"  // 暂缓结清时按原始暂缓总量反响伤害的比例（千分比）。

	// 冷却、窗口与归墟印记
	ParamReductionMS ParamKey = "reduction_ms" // 缩短主动技能冷却的时长（毫秒）。
	ParamSoloMS      ParamKey = "solo_ms"      // 单人作战时额外叠加到自身减冷却的时长（毫秒）。
	ParamWindowMS    ParamKey = "window_ms"    // 配合窗口的有效时长（毫秒）。
	ParamScope       ParamKey = "scope"        // 配合窗口作用域：1 整个技能共用、2 按目标分别登记。
	ParamRecordRatio ParamKey = "record_ratio" // 归墟印记结算伤害占累计直接伤害的比例（千分比）。
	ParamBonusRatio  ParamKey = "bonus_ratio"  // 印记目标提前死亡转移时额外提高结算伤害的比例（千分比）。
)
