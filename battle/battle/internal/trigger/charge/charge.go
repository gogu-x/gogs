// Package charge 处理有效命中和联动补充的积攒值。
package charge

import (
	"github.com/gogu-x/gogs/battle/battle/internal/trigger/event"
	"github.com/gogu-x/gogs/battle/battle/internal/trigger/onattack"
)

// Rule 只监听持有者的有效攻击。技能可以只积攒，也可以在达到阈值后触发。
type Rule struct {
	Threshold int64 // 触发效果需要积攒的数值，也是积攒上限。
	Gain      int64 // 每命中一个有效目标增加的数值。
	Trigger   bool  // 满值后是否允许本次攻击触发效果。
}

// Advance 计算一次完整行动带来的积攒和触发资格，满值后最多触发一次。
func (r Rule) Advance(ctx event.Context, owner event.Unit, current int64) (int64, bool) {
	// 只有持有者自己的有效攻击才能积攒，队友和敌人的攻击不计入。
	if !onattack.Match(ctx, owner, event.Self) {
		return current, false
	}
	current = Add(current, r.Threshold, r.Gain, ctx.Hits)

	// 有些技能只负责积攒，即便满值也要保留给后续技能使用。
	if !r.Trigger {
		return current, false
	}

	// 积攒未满时保留进度，等待下次有效攻击。
	if current < r.Threshold {
		return current, false
	}
	return current, true
}

// Add 按有效命中数逐次累加，满值截断，避免乘法溢出及本次多余命中带到下一轮。
func Add(current, threshold, gain int64, hits int) int64 {
	// 每个有效命中目标提供一次积攒机会。
	for i := 0; i < hits; i++ {
		// 已经满值时停止积攒，剩余命中不带到下一轮。
		if current >= threshold {
			break
		}
		// 本次增加量最多补满剩余额度，避免先相加再截断导致溢出。
		current += min(gain, threshold-current)
	}
	return current
}
