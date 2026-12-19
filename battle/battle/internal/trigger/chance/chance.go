// Package chance 处理被动的千分比概率判定。
package chance

// Match 未配置概率或必定触发时不消耗随机数。
func Match(permille int32, rng interface{ Permille() int64 }) bool {
	// 配置为 0 表示沿用默认的必定触发规则，跳过随机抽取。
	if permille == 0 {
		return true
	}

	// 1000‰ 表示百分之百触发，同样不消耗随机数。
	if permille == 1000 {
		return true
	}

	// 抽取一次，随机值严格小于配置值时才触发。
	return rng.Permille() < int64(permille)
}
