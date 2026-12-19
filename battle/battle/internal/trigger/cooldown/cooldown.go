// Package cooldown 判断按战斗毫秒时间计算的被动冷却。
package cooldown

// Ready 首次触发不受限，恰好到达冷却终点时可以再次触发。
func Ready(last map[int32]int64, id int32, nowMS, durationMS int64) bool {
	at, ok := last[id]
	// 没有成功触发过的记录，首次触发无需等待。
	if !ok {
		return true
	}

	// 从上次成功触发时开始计时，等待时间达到冷却时长即可再次触发。
	return nowMS-at >= durationMS
}
