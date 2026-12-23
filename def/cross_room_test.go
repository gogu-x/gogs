package def

import (
	"testing"

	"github.com/google/uuid"
)

// TestCrossRoomRoute 验证跨服房间自路由编号的编码与解析校验。
func TestCrossRoomRoute(t *testing.T) {
	rawUUID := uuid.NewString()
	roomID := CrossRoomID(3, 5, rawUUID)
	serverID, nodeID, ok := CrossRoomRoute(roomID)
	if !ok || serverID != 3 || nodeID != 5 {
		t.Fatalf("解析跨服房间编号失败: roomID=%s server=%d node=%d ok=%v", roomID, serverID, nodeID, ok)
	}
	for _, invalid := range []string{"", "0:1:" + rawUUID, "1:0:" + rawUUID, "1:2:not-a-uuid", "1:2"} {
		if _, _, valid := CrossRoomRoute(invalid); valid {
			t.Fatalf("错误接受了非法房间编号 %q", invalid)
		}
	}
}
