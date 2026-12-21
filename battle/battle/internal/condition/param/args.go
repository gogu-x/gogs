// Package param 定义原子条件只读参数和数值比较方式。
package param

import (
	"cmp"

	"github.com/gogu-x/gogs/battle/battle/internal/skill"
)

const (
	Owner  int32 = 1
	Target int32 = 2
	Actor  int32 = 3
)

// Args 在配置编译时绑定，不依赖任何效果参数的下标。
type Args struct {
	Value   int64
	Ref     int32
	Compare skill.Compare
}

// Unit 根据引用对象读取本次判定需要的单位。
func (a Args) Unit(c skill.Context) skill.Unit {
	switch a.Ref {
	case Owner:
		return c.OwnerUnit()
	case Target:
		return c.TargetUnit()
	case Actor:
		return c.ActorUnit()
	}
	return nil
}

// Number 直接比较计数或结算值。
func (a Args) Number(v int64) bool { return a.test(cmp.Compare(v, a.Value)) }

// Ratio 用交叉乘法比较千分比，保留边界精度。
func (a Args) Ratio(v, maxValue int64) bool {
	return maxValue > 0 && a.test(skill.CompareRatio(v, maxValue, a.Value, 1000))
}

// test 将数值比较结果映射到配置中的运算符。
func (a Args) test(order int) bool {
	switch a.Compare {
	case skill.CompareEqual:
		return order == 0
	case skill.CompareNotEqual:
		return order != 0
	case skill.CompareLess:
		return order < 0
	case skill.CompareAtLeast:
		return order >= 0
	case skill.CompareGreater:
		return order > 0
	case skill.CompareAtMost:
		return order <= 0
	}
	return false
}
