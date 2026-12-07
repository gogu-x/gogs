package def

// 全服任务类型编号，TaskCfg.task_type 与 ActvTaskCfg.goal_type 直接填写；活动和玩法任务共用同一套编号，新增类型只能追加。
// 101 原为查看修炼，已废弃，不得复用。
// 条件参数为空表示不限条件，否则事件参数等于任一条件参数时计数。
const (
	TaskLogin           uint32 = 1   // 有效登录天数，每个自然日最多计一次，无条件参数。
	TaskActvDraw        uint32 = 2   // 活动成功抽奖次数，参数为奖池编号。
	TaskActvExchange    uint32 = 3   // 活动成功兑换份数，参数为商品编号。
	TaskUsePill         uint32 = 102 // 服用丹药次数，参数为丹药资源编号。
	TaskBreakthrough    uint32 = 103 // 境界突破次数，无条件参数。
	TaskChangeEquipment uint32 = 104 // 穿戴装备次数，无条件参数。
	TaskLearnTalent     uint32 = 105 // 学习天赋次数，无条件参数。
	TaskUpgradeSoulJade uint32 = 106 // 魂玉升级次数，无条件参数。
	TaskRefineSoulJade  uint32 = 107 // 魂玉洗练次数，无条件参数。
	TaskBattleWin       uint32 = 108 // 战斗胜利次数，参数为战斗类型。
)

// IsTaskType 判断任务类型编号是否为已定义的全服任务类型，供配置校验使用。
func IsTaskType(goal uint32) bool {
	switch goal {
	case TaskLogin,
		TaskActvDraw,
		TaskActvExchange,
		TaskUsePill,
		TaskBreakthrough,
		TaskChangeEquipment,
		TaskLearnTalent,
		TaskUpgradeSoulJade,
		TaskRefineSoulJade,
		TaskBattleWin:
		return true
	}
	return false
}
