package ipb

// GMOnline 心跳只取总数，指定 UID 时查询单个玩家。
type GMOnline struct {
	UID              uint64
	Count            uint32
	Online, Resident bool
}

// GMState 仅由管理入口校验回执后投递给网关。
type GMState struct{ Open bool }
