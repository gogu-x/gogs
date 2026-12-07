package event

import "github.com/gogu-x/tree/task"

// AccumulateMatchAny 是全服任务公共计数规则：任务条件参数为空时不限条件，否则事件参数等于任一条件参数时累加数量。
func AccumulateMatchAny(current task.Instance, event task.Event) (int64, bool) {
	params := current.GetParams()
	matched := len(params) == 0
	for _, v := range params {
		if v == event.GetParam() {
			matched = true
			break
		}
	}
	if !matched {
		return current.GetProgress(), false
	}
	return task.Accumulate(current, event)
}
