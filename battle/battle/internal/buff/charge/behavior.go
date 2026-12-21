// Package charge 实现配置驱动的积攒触发型自身 Buff 行为（如冰爆、天雷及未来任意新积攒 Buff）。
package charge

import (
	"fmt"

	"github.com/gogu-x/gogs/battle/battle/internal/buff/spec"
	"github.com/gogu-x/gogs/battle/battle/internal/skill"
)

// State 保存单个积攒型自身 Buff 的当前层数、触发阈值与每次命中增量。
type State struct {
	Current   int64
	Threshold int64
	Gain      int64
}

// Behavior 实现积攒触发型自身 Buff 的通用行为。
type Behavior struct{}

// Check 校验积攒型 Buff 的阈值、策略与单次增量参数。
func (Behavior) Check(cfg *spec.Config) error {
	if cfg.MaxStacks <= 0 {
		return fmt.Errorf("积攒型 Buff %d 的触发阈值 max_stacks 须为正", cfg.ID)
	}
	if cfg.StackPolicy != spec.StackConsumeOnFull {
		return fmt.Errorf("积攒型 Buff %d 的叠加策略必须为 StackConsumeOnFull(1)", cfg.ID)
	}
	if cfg.DurationMS < 0 {
		return fmt.Errorf("积攒型 Buff %d 的持续时长不能为负", cfg.ID)
	}
	if err := cfg.Require(spec.ParamGain); err != nil {
		return err
	}
	if cfg.Param(spec.ParamGain) <= 0 {
		return fmt.Errorf("积攒型 Buff %d 的单次积攒增量 gain 须为正", cfg.ID)
	}
	return nil
}

// NewState 为挂载到单位上的积攒型 Buff 初始化运行时进度。
func (Behavior) NewState(cfg *spec.Config) spec.State {
	return &State{
		Threshold: cfg.MaxStacks,
		Gain:      cfg.Param(spec.ParamGain),
	}
}

// Progress 返回当前积攒进度与触发阈值。
func (Behavior) Progress(state spec.State) (current, threshold int64) {
	s, ok := state.(*State)
	if !ok || s == nil {
		return 0, 0
	}
	return s.Current, s.Threshold
}

// AddHits 按一次攻击的有效命中数累加进度，返回是否已达标可触发。
func (Behavior) AddHits(state spec.State, hits int) bool {
	s, ok := state.(*State)
	if !ok || s == nil {
		return false
	}
	s.Current = skill.ChargeAdd(s.Current, s.Threshold, s.Gain, hits)
	return s.Current >= s.Threshold
}

// AddExternal 由跨 Buff 联动补充积攒值，未满时按额外概率再判定 1 点，返回是否产生了实际增量。
func (Behavior) AddExternal(state spec.State, gain int64, extraChance int32, extraFn func(int32) int64) bool {
	s, ok := state.(*State)
	if !ok || s == nil || gain <= 0 {
		return false
	}
	before := s.Current
	s.Current = skill.ChargeAdd(before, s.Threshold, gain, 1)
	if s.Current < s.Threshold && extraFn != nil {
		s.Current += extraFn(extraChance)
	}
	return s.Current > before
}

// Consume 在满层触发释放后消耗积攒进度归零。
func (Behavior) Consume(state spec.State) {
	if s, ok := state.(*State); ok && s != nil {
		s.Current = 0
	}
}
