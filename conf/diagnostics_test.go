package conf

import "testing"

// TestPprofAddresses 验证诊断端口随各自编号变化，且区分 game 与 Gate。
func TestPprofAddresses(t *testing.T) {
	serverID, gateID := ServerID, GateID
	t.Cleanup(func() { ServerID, GateID = serverID, gateID })
	ServerID, GateID = 1, 2
	if GamePprofAddr() != "127.0.0.1:1501" || GatePprofAddr() != "127.0.0.1:2502" {
		t.Fatalf("诊断端口未按服务编号生成，Game=%s Gate=%s", GamePprofAddr(), GatePprofAddr())
	}
	ServerID, GateID = 974, 74
	if GamePprofAddr() != "127.0.0.1:2474" || GatePprofAddr() != "127.0.0.1:2574" {
		t.Fatalf("诊断端口没有随编号变化，Game=%s Gate=%s", GamePprofAddr(), GatePprofAddr())
	}
}
