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
	ConditionNone        ConditionType = 0 // 未指定。
	ConditionAlways      ConditionType = 1 // 无附加条件。
	ConditionReady       ConditionType = 2 // 持有者存活且冷却结束。
	ConditionCharge      ConditionType = 3 // 按命中次数积攒。
	ConditionEvery       ConditionType = 4 // 每达到指定次数。
	ConditionChance      ConditionType = 5 // 按千分比概率判定。
	ConditionComboWindow ConditionType = 7 // 在指定时间内完成组合。

	// 已移除的条件编号不复用。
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

	EffectIceBurst       EffectType = 4  // 冰爆。
	EffectThunder        EffectType = 5  // 天雷。
	EffectFrost          EffectType = 6  // 凝霜。
	EffectShatter        EffectType = 7  // 碎冰。
	EffectIcicle         EffectType = 8  // 冰锥。
	EffectIceArmor       EffectType = 9  // 玄冰甲。
	EffectThunderHaste   EffectType = 10 // 疾雷。
	EffectShock          EffectType = 11 // 感电。
	EffectNineThunder    EffectType = 12 // 九霄劫。
	EffectThunderSilence EffectType = 13 // 雷殛。
	EffectFrostLink      EffectType = 14 // 霜雷引。
	EffectFrostThunder   EffectType = 15 // 劫霜鸣。

	EffectBreakLine     EffectType = 16 // 破阵。
	EffectPartnerShot   EffectType = 17 // 合刃。
	EffectHeartGuard    EffectType = 18 // 护心。
	EffectPulse         EffectType = 19 // 振脉。
	EffectDoubleEdge    EffectType = 20 // 双刃。
	EffectWatch         EffectType = 21 // 守望。
	EffectSpring        EffectType = 22 // 引泉。
	EffectIgnite        EffectType = 23 // 焚天。
	EffectRescue        EffectType = 24 // 续脉。
	EffectNectar        EffectType = 25 // 饮霞。
	EffectDeferWound    EffectType = 26 // 镇岳。
	EffectSeal          EffectType = 27 // 封灵。
	EffectPoison        EffectType = 28 // 蚀骨。
	EffectMoon          EffectType = 29 // 月轮。
	EffectEvade         EffectType = 30 // 掠影。
	EffectHarmony       EffectType = 31 // 和鸣。
	EffectInsight       EffectType = 32 // 天机。
	EffectAbyss         EffectType = 33 // 归墟。
	EffectRend          EffectType = 34 // 裂甲。
	EffectClearPath     EffectType = 35 // 开路。
	EffectPierce        EffectType = 36 // 穿杨。
	EffectScatter       EffectType = 37 // 连珠。
	EffectRampart       EffectType = 38 // 山垒。
	EffectReflectShield EffectType = 39 // 反震。
	EffectChargeStrike  EffectType = 40 // 奔袭。
	EffectPack          EffectType = 41 // 狼群。
	EffectBloodBlade    EffectType = 42 // 血刃。
	EffectReturnDragon  EffectType = 45 // 回龙。
	EffectLotus         EffectType = 46 // 莲心。
	EffectPetals        EffectType = 47 // 花雨。
	EffectSpread        EffectType = 48 // 燎原。
	EffectDetonate      EffectType = 49 // 熔心。
	EffectRestore       EffectType = 51 // 回魂。
	EffectMutual        EffectType = 52 // 相濡。
	EffectOverflow      EffectType = 53 // 游鳞。
	EffectAvert         EffectType = 54 // 化劫。
	EffectChime         EffectType = 55 // 钟鸣。
	EffectCurse         EffectType = 56 // 禁咒。
	EffectMarrow        EffectType = 58 // 腐髓。
	EffectVenomBurst    EffectType = 59 // 毒爆。
	EffectCrescent      EffectType = 61 // 缺月。
	EffectFeather       EffectType = 63 // 拂羽。
	EffectBattleSong    EffectType = 65 // 战歌。
	EffectRotation      EffectType = 66 // 斗转。
	EffectShift         EffectType = 67 // 移星。
	EffectDevour        EffectType = 68 // 吞星。
	EffectRupture       EffectType = 69 // 破界。
	EffectSplit         EffectType = 70 // 分春。
	EffectCleanse       EffectType = 71 // 涤尘。
	EffectGift          EffectType = 73 // 留锋。
	EffectMelt          EffectType = 74 // 融雪。
	EffectDrawThunder   EffectType = 75 // 引雷。
	EffectSpringThunder EffectType = 77 // 春雷。
	EffectRegulate      EffectType = 79 // 调息。
	EffectReplyShield   EffectType = 82 // 还锋。
	EffectBrotherhood   EffectType = 83 // 同袍。
	EffectOpenWindow    EffectType = 84 // 登记配合窗口。

	// 通用效果：不按技能命名，作用对象由效果行 target_rule 选取，数值从 params 按参数名读取。
	// 43、44、50、57、60、62、64、72、76、78、80、81 为已停用的按技能命名的效果，编号不再复用。
	EffectAttackChange     EffectType = 85 // 攻击增减，参数 value,duration_ms。
	EffectDefenseChange    EffectType = 86 // 防御增减，参数 value,duration_ms。
	EffectSpeedChange      EffectType = 87 // 速度增减，参数 value,duration_ms。
	EffectExtraAttack      EffectType = 88 // 追加攻击，参数 coefficient,crit。
	EffectHealingBonus     EffectType = 89 // 受疗加成，参数 value,duration_ms。
	EffectBasicDamageBonus EffectType = 90 // 普攻增伤，参数 value,duration_ms。
	EffectDamageReduction  EffectType = 91 // 直接减伤，参数 value,duration_ms。
	EffectControlImmunity  EffectType = 92 // 控制免疫，参数 duration_ms。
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
