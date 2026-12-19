// Package gm 定义后台与游戏服共用的指令描述、通用参数校验和执行标识，不依赖具体业务模块。
package gm

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Scope 表示操作员选择的业务目标范围。
type Scope string

const (
	Player Scope = "player"
	Server Scope = "server"
	Global Scope = "global"
)

// ExecuteMode 决定一条指令拆分执行明细的粒度。
type ExecuteMode string

const (
	PerPlayer ExecuteMode = "per_player"
	PerServer ExecuteMode = "per_server"
	PerNode   ExecuteMode = "per_node"
	Once      ExecuteMode = "once"

	// CatalogVersion 在路由或参数语义不兼容时升级，防止新旧节点混用。
	CatalogVersion = "1"
)

// Param 按指令行中的位置描述参数，可选参数只出现在末尾。
type Param struct {
	Name     string `json:"name"`
	Title    string `json:"title"`
	Type     string `json:"type"`
	Required bool   `json:"required"`
}

// Command 由服务端确定执行方式、读写属性和审批要求。
type Command struct {
	Name        string      `json:"name"`
	Title       string      `json:"title"`
	Description string      `json:"description"`
	Scopes      []Scope     `json:"scopes"`
	Mode        ExecuteMode `json:"mode"`
	Params      []Param     `json:"params"`
	Permission  string      `json:"permission"`
	ReadOnly    bool        `json:"readOnly"`
	NeedApprove bool        `json:"needApprove"`
}

// Clone 复制包含切片的指令定义。
func (cmd Command) Clone() Command {
	cmd.Scopes = slices.Clone(cmd.Scopes)
	cmd.Params = slices.Clone(cmd.Params)
	return cmd
}

// Split 只解析单行命令，是否注册由对应执行端判断。
func Split(line string) (string, []string, string) {
	if len(line) > 512 || strings.ContainsAny(line, "\r\n\x00") {
		return "", nil, "invalid"
	}
	fields := strings.Fields(line)
	if len(fields) == 0 {
		return "", nil, "invalid"
	}
	return fields[0], fields[1:], ""
}

// Validate 检查声明的范围、参数数量和类型，具体业务限制由执行端处理。
func (cmd Command) Validate(scope Scope, args []string) string {
	if !slices.Contains(cmd.Scopes, scope) {
		return "invalid_scope"
	}
	if len(args) > len(cmd.Params) {
		return "invalid"
	}
	for i, param := range cmd.Params {
		if i >= len(args) {
			if param.Required {
				return "invalid"
			}
			continue
		}
		switch param.Type {
		case "int32", "int64":
			bits := 64
			if param.Type == "int32" {
				bits = 32
			}
			if _, err := strconv.ParseInt(args[i], 10, bits); err != nil {
				return "invalid"
			}
		case "string":
		default:
			return "invalid"
		}
	}
	return ""
}

// ExecutionID 使用逻辑执行目标生成稳定标识，换节点不改变玩家或区服的执行标识。
func ExecutionID(task string, mode ExecuteMode, sid, node int, uid uint64) string {
	switch mode {
	case PerPlayer:
		return fmt.Sprintf("%s/p/%d/%d", task, sid, uid)
	case PerNode:
		return fmt.Sprintf("%s/n/%d/%d", task, sid, node)
	case PerServer:
		return fmt.Sprintf("%s/s/%d", task, sid)
	case Once:
		return task + "/project"
	}
	return ""
}
