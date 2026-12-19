package gm

import "testing"

// TestSplit 验证公共包可以解析未见过的指令，只限制通用格式。
func TestSplit(t *testing.T) {
	name, args, code := Split("  future.cmd  7 hello ")
	if code != "" || name != "future.cmd" || len(args) != 2 || args[0] != "7" || args[1] != "hello" {
		t.Fatal(name, args, code)
	}
	for _, line := range []string{" ", "one\ntwo", "one\rtwo", "x\x00"} {
		if _, _, code := Split(line); code != "invalid" {
			t.Fatal(line, code)
		}
	}
}

// TestValidate 验证注册描述的通用参数和副本隔离。
func TestValidate(t *testing.T) {
	cmd := Command{Scopes: []Scope{Server}, Params: []Param{{Type: "int32", Required: true}, {Type: "string"}}}
	other := cmd.Clone()
	other.Scopes[0], other.Params[0].Type = Global, "string"
	if cmd.Validate(Global, nil) != "invalid_scope" || cmd.Validate(Server, nil) != "invalid" ||
		cmd.Validate(Server, []string{"2147483648"}) != "invalid" || cmd.Validate(Server, []string{"1"}) != "" ||
		cmd.Validate(Server, []string{"-1", "value"}) != "" || cmd.Validate(Server, []string{"1", "a", "b"}) != "invalid" {
		t.Fatal(cmd)
	}
}

// TestExecutionID 验证仅逐节点的执行编号随节点改变。
func TestExecutionID(t *testing.T) {
	keys := map[string]bool{}
	for _, mode := range []ExecuteMode{PerPlayer, PerServer, PerNode, Once} {
		id := ExecutionID("task", mode, 1, 0, 12)
		other := ExecutionID("task", mode, 1, 1, 12)
		if id == "" || keys[id] || (mode == PerNode) != (id != other) {
			t.Fatal(mode, id, other)
		}
		keys[id] = true
	}
}
