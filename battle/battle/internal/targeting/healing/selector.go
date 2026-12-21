// Package healing 按本次实际恢复量为直接治疗联动排序目标。
package healing

import (
	"cmp"
	"slices"
)

// Order 按实回量降序、次级比较器升序返回有效治疗项的下标序列。
func Order(amounts []int64, less func(i, j int) bool) []int {
	indices := make([]int, 0, len(amounts))
	for i, amt := range amounts {
		if amt > 0 {
			indices = append(indices, i)
		}
	}
	slices.SortStableFunc(indices, func(a, b int) int {
		if amounts[a] != amounts[b] {
			return cmp.Compare(amounts[b], amounts[a])
		}
		switch {
		case less(a, b):
			return -1
		case less(b, a):
			return 1
		default:
			return 0
		}
	})
	return indices
}
