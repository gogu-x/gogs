package def

// CrossRoomID 将跨服房间的节点路由与唯一编号拼装为自路由房间编号。
func CrossRoomID(server, node int, id string) string {
	return BattleRoomID(server, node, id)
}

// CrossRoomRoute 从跨服房间编号解析目标 Cross 节点的 server 与 node 标识。
func CrossRoomRoute(id string) (int, int, bool) {
	return BattleRoomRoute(id)
}
