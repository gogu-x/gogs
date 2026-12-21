package spec

import (
	"fmt"

	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
)

// Config 是 BattleBuffCfg 一行编译后的只读效果 Buff 配置快照。
type Config struct {
	ID           int32
	Name         string
	Type         BuffType
	ReportType   pb.EffectType
	DurationMS   int64
	MaxStacks    int64
	StackPolicy  StackPolicy
	DispelPolicy DispelPolicy
	Params       map[ParamKey]int64
}

// NewParams 按参数名组装 Buff 专属参数，名字为空、重复或与数值个数不符时返回错误。
func NewParams(keys []string, values []int64) (map[ParamKey]int64, error) {
	if len(keys) != len(values) {
		return nil, fmt.Errorf("Buff 参数名 %d 个，数值 %d 个", len(keys), len(values))
	}
	params := make(map[ParamKey]int64, len(keys))
	for i, raw := range keys {
		key := ParamKey(raw)
		if _, dup := params[key]; key == "" || dup {
			return nil, fmt.Errorf("Buff 参数名 %q 为空或重复", raw)
		}
		params[key] = values[i]
	}
	return params, nil
}

// Param 按参数键读取专属参数，键已在 Check 中校验过。
func (c *Config) Param(name ParamKey) int64 { return c.Params[name] }

// Has 判断专属参数中是否配置了指定参数键。
func (c *Config) Has(name ParamKey) bool {
	_, ok := c.Params[name]
	return ok
}

// Optional 按参数键读取可选专属参数，未配置时返回默认值。
func (c *Config) Optional(name ParamKey, def int64) int64 {
	if v, ok := c.Params[name]; ok {
		return v
	}
	return def
}

// Require 要求参数恰好为给定的参数键集合，供各 Buff 行为的 Check 使用。
func (c *Config) Require(names ...ParamKey) error {
	if len(c.Params) != len(names) {
		return fmt.Errorf("Buff 参数应为 %v", names)
	}
	for _, name := range names {
		if _, ok := c.Params[name]; !ok {
			return fmt.Errorf("缺少 Buff 参数 %s，参数应为 %v", name, names)
		}
	}
	return nil
}

// Allow 要求所有必填参数存在，且不允许出现必填和可选集合之外的参数键。
func (c *Config) Allow(required, optional []ParamKey) error {
	for _, name := range required {
		if _, ok := c.Params[name]; !ok {
			return fmt.Errorf("缺少 Buff 参数 %s，必填 %v，可选 %v", name, required, optional)
		}
	}
	for name := range c.Params {
		if !containsKey(required, name) && !containsKey(optional, name) {
			return fmt.Errorf("未知 Buff 参数 %s，必填 %v，可选 %v", name, required, optional)
		}
	}
	return nil
}

func containsKey(list []ParamKey, target ParamKey) bool {
	for _, item := range list {
		if item == target {
			return true
		}
	}
	return false
}

// State 是挂在单位上的单个效果 Buff 实例所持有的运行时状态。
type State any

// Behavior 是所有可配置效果 Buff 的统一行为接口（与 skill.Action 对称）：
// Check 在编译配置期校验合法性，NewState 为每个挂到单位上的实例创建独立运行时状态。
type Behavior interface {
	Check(cfg *Config) error
	NewState(cfg *Config) State
}

// ChargeHook 是积攒触发型自身 Buff 的行为扩展接口：
// 引擎统一通过此接口驱动任意数量、任意种类的积攒型 Buff，不硬编码具体 Buff 名称。
type ChargeHook interface {
	Behavior
	Progress(state State) (current, threshold int64)
	AddHits(state State, hits int) bool
	AddExternal(state State, gain int64, extraChance int32, extraFn func(int32) int64) bool
	Consume(state State)
}

// Instance 表示战中挂在某个单位上的一个效果 Buff 实例。
type Instance struct {
	ID       int32
	Config   *Config
	Behavior Behavior
	State    State
}

// NewInstance 按配置与行为构造运行时 Buff 实例。
func NewInstance(cfg *Config, b Behavior) (*Instance, error) {
	if cfg == nil || b == nil {
		return nil, fmt.Errorf("Buff 配置或行为不能为空")
	}
	if err := b.Check(cfg); err != nil {
		return nil, err
	}
	return &Instance{
		ID:       cfg.ID,
		Config:   cfg,
		Behavior: b,
		State:    b.NewState(cfg),
	}, nil
}
