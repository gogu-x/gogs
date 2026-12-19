// Package combo 处理多个核心被动的限时共鸣条件。
package combo

// Consume 所有来源都在时间窗口内时消耗配对，窗口末端仍可触发。
func Consume(last map[int32]int64, sources []int32, nowMS, windowMS int64) bool {
	// 共鸣至少需要两个核心被动参与。
	if len(sources) < 2 {
		return false
	}

	for _, id := range sources {
		at, ok := last[id]
		// 任一核心尚未触发或记录已被上次共鸣消耗，都要继续等待。
		if !ok {
			return false
		}

		// 超过窗口才失效，恰好相隔指定毫秒数时仍可共鸣。
		if nowMS-at > windowMS {
			return false
		}
	}

	// 全部符合后才消耗这组时间记录，保留各核心的累计触发次数。
	for _, id := range sources {
		delete(last, id)
	}
	return true
}
