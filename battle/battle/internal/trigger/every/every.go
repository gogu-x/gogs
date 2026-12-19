// Package every 判断事件或核心被动的累计触发次数。
package every

// Match 未设置周期或周期为一时每次触发，否则只在第 N 次的整数倍时触发。
func Match(count, n int32) bool {
	// 周期为 0 或 1 时每次都能通过，也避免用 0 取余。
	if n <= 1 {
		return true
	}

	// 只在累计次数为周期的整数倍时通过，例如每两次天雷在第 2、4、6 次生效。
	return count%n == 0
}
