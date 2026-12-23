package conf

import "testing"

// TestPprofAddresses 验证诊断端口随各自编号变化，且区分 game、Gate 与 Cross。
func TestPprofAddresses(t *testing.T) {
	serverID, gateID, nodeID := ServerID, GateID, NodeId
	t.Cleanup(func() { ServerID, GateID, NodeId = serverID, gateID, nodeID })
	ServerID, GateID, NodeId = 1, 2, 3
	if GamePprofAddr() != "127.0.0.1:1501" || GatePprofAddr() != "127.0.0.1:2502" || CrossPprofAddr() != "127.0.0.1:3503" {
		t.Fatalf("诊断端口未按服务编号生成，Game=%s Gate=%s Cross=%s", GamePprofAddr(), GatePprofAddr(), CrossPprofAddr())
	}
	ServerID, GateID, NodeId = 974, 74, 15
	if GamePprofAddr() != "127.0.0.1:2474" || GatePprofAddr() != "127.0.0.1:2574" || CrossPprofAddr() != "127.0.0.1:3515" {
		t.Fatalf("诊断端口没有随编号变化，Game=%s Gate=%s Cross=%s", GamePprofAddr(), GatePprofAddr(), CrossPprofAddr())
	}
}
