// Package debuff 判断命中目标是否具有强化所需的负面状态。
package debuff

import pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"

// Match 对单个状态检查减速、眩晕和沉默，其他负面属性不计入碎冰。
func Match(kind pb.StatusType, speedFlat int64) bool {
	// 眩晕可以直接满足碎冰的强化条件。
	if kind == pb.StatusType_STATUS_TYPE_STUN {
		return true
	}

	// 沉默也可以单独触发碎冰强化。
	if kind == pb.StatusType_STATUS_TYPE_SILENCE {
		return true
	}

	// 除了这两种控制效果，只检查能改变属性的状态。
	if kind != pb.StatusType_STATUS_TYPE_ATTRIBUTE_MODIFIER {
		return false
	}

	// 只要当前这条状态降低了速度就算减速，单独降低攻击或防御不算。
	return speedFlat < 0
}
