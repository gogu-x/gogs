// Package buff 汇总所有配置驱动效果 Buff 行为包，统一对外提供类型契约与行为注册表。
package buff

import (
	"fmt"
	"strings"

	"github.com/gogu-x/gogs/battle/battle/internal/buff/charge"
	"github.com/gogu-x/gogs/battle/battle/internal/buff/spec"
	"github.com/gogu-x/gogs/glconf"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
)

// 对外重导出 spec 契约与枚举，调用方只需依赖 buff 包。
type (
	BuffType     = spec.BuffType
	StackPolicy  = spec.StackPolicy
	DispelPolicy = spec.DispelPolicy
	ParamKey     = spec.ParamKey
	Config       = spec.Config
	State        = spec.State
	Behavior     = spec.Behavior
	ChargeHook   = spec.ChargeHook
	Instance     = spec.Instance
)

const (
	BuffNone   = spec.BuffNone
	BuffCharge = spec.BuffCharge

	StackNone          = spec.StackNone
	StackConsumeOnFull = spec.StackConsumeOnFull
	StackRefresh       = spec.StackRefresh
	StackIndependent   = spec.StackIndependent

	DispelNone    = spec.DispelNone
	DispelBuff    = spec.DispelBuff
	DispelControl = spec.DispelControl

	ParamGain = spec.ParamGain
)

// NewParams 按参数名组装 Buff 专属参数。
func NewParams(keys []string, values []int64) (map[ParamKey]int64, error) {
	return spec.NewParams(keys, values)
}

// NewInstance 按配置与行为构造运行时 Buff 实例。
func NewInstance(cfg *Config, b Behavior) (*Instance, error) {
	return spec.NewInstance(cfg, b)
}

var registeredBehaviors = map[BuffType]Behavior{
	BuffCharge: charge.Behavior{},
}

// Lookup 按配置指定的 BuffType 返回对应的效果 Buff 行为处理器，未注册时返回 nil。
func Lookup(kind BuffType) Behavior { return registeredBehaviors[kind] }

// Compile 将 BattleBuffCfg 配置行编译为经 Behavior.Check 校验后的只读 Buff 配置快照。
func Compile(row *glconf.BattleBuffCfg) (*Config, Behavior, error) {
	if row == nil || row.CfgID <= 0 {
		return nil, nil, fmt.Errorf("效果 Buff 配置不存在或编号无效")
	}
	kind := BuffType(row.BehaviorType)
	behavior := Lookup(kind)
	if behavior == nil {
		return nil, nil, fmt.Errorf("效果 Buff %d 的行为类型 %d 未注册", row.CfgID, row.BehaviorType)
	}
	var keys []string
	if row.ParamKeys != "" {
		keys = strings.Split(row.ParamKeys, ",")
	}
	values := make([]int64, len(row.Params))
	for i, v := range row.Params {
		values[i] = int64(v)
	}
	params, err := NewParams(keys, values)
	if err != nil {
		return nil, nil, fmt.Errorf("效果 Buff %d: %w", row.CfgID, err)
	}
	cfg := &Config{
		ID:           row.CfgID,
		Name:         row.Name,
		Type:         kind,
		ReportType:   pb.EffectType(row.ReportType),
		DurationMS:   int64(row.DurationMS),
		MaxStacks:    int64(row.MaxStacks),
		StackPolicy:  StackPolicy(row.StackPolicy),
		DispelPolicy: DispelPolicy(row.DispelPolicy),
		Params:       params,
	}
	if err := behavior.Check(cfg); err != nil {
		return nil, nil, err
	}
	return cfg, behavior, nil
}
