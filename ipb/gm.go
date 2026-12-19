package ipb

// GMOnline 心跳只取总数，指定 UID 时查询单个玩家。
type GMOnline struct {
	UID              uint64
	Count            uint32
	Online, Resident bool
}

// GMState 仅由管理入口校验回执后投递给网关。
type GMState struct{ Open bool }

// GMOpenActv 由已验签的区服负责节点通知活动 Actor 补开当前轮次。
type GMOpenActv struct {
	ConfigID  int32
	ExpiresAt int64 // 管理指令过期时间，使用实际 Unix 秒。
}
