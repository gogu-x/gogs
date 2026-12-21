// Package spec 定义与 skill 对称的配置驱动效果 Buff 行为契约、枚举与具名参数键。
package spec

// BuffType 对应 BattleBuffCfg.behavior_type，配置编号固定。
type BuffType int32

const (
	BuffNone   BuffType = 0 // 未指定。
	BuffCharge BuffType = 1 // 积攒触发型自身 Buff（满层消耗归零并触发配置效果）。
)

// StackPolicy 对应 BattleBuffCfg.stack_policy，指定同名 Buff 的叠加与消耗策略。
type StackPolicy int32

const (
	StackNone          StackPolicy = 0 // 未指定。
	StackConsumeOnFull StackPolicy = 1 // 叠满阈值后消耗归零并触发。
	StackRefresh       StackPolicy = 2 // 叠层并刷新持续时间。
	StackIndependent   StackPolicy = 3 // 按施加者独立叠加与计时。
)

// DispelPolicy 对应 BattleBuffCfg.dispel_policy，指定 Buff 是否允许被驱散或净化。
type DispelPolicy int32

const (
	DispelNone    DispelPolicy = 0 // 不可驱散（如常驻积攒型自身 Buff）。
	DispelBuff    DispelPolicy = 1 // 可被驱散增益效果移除。
	DispelControl DispelPolicy = 2 // 可被净化解控效果移除。
)

// ParamKey 对应 BattleBuffCfg.param_keys 中的具名参数键。
type ParamKey string

const (
	ParamGain ParamKey = "gain" // 每次有效触发事件增加的积攒层数。
)
