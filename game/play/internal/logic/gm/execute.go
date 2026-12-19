// Package gm 在玩家 Actor 内执行来自管理后台的玩家指令。
package gm

import (
	"crypto/sha256"
	"strings"
	"time"

	"github.com/gogu-x/gogs/game/play/internal/player"
	"github.com/gogu-x/gogs/gmt/gm"
)

// Request 保存玩家指令和对应的任务、执行编号及过期时间。
type Request struct {
	Task        string
	ExecutionID string
	ExpiresAt   int64
	Scope       gm.Scope
	ReadOnly    bool
	Line        string
}

// Result 描述执行结果以及本次调用是否需要推送资源变化。
type Result struct {
	Code          string
	Output        string
	AssetsChanged bool
	WaitForSave   bool
}

type route struct {
	spec        gm.Command
	invalidArgs func([]string) string
	apply       func(*player.Player, string, []string) Result
}

// routes 将玩家指令定义与处理函数绑定，展示顺序与注册顺序一致。
var routes = []route{
	{
		spec: gm.Command{
			Name: "player.info", Title: "查询玩家信息", Description: "读取角色名称、等级和 UID。",
			Scopes: []gm.Scope{gm.Player}, Mode: gm.PerPlayer, ReadOnly: true, Permission: "player.info", Params: []gm.Param{},
		},
		apply: playerInfo,
	},
	{
		spec: gm.Command{
			Name: "asset.adjust", Title: "增减玩家资源", Description: "仅支持普通资源。负数表示扣除，可指定执行前必须满足的余额。",
			Scopes: []gm.Scope{gm.Player}, Mode: gm.PerPlayer, NeedApprove: true, Permission: "asset.adjust",
			Params: []gm.Param{
				{Name: "itemID", Title: "资源编号", Type: "int32", Required: true},
				{Name: "count", Title: "增减数量", Type: "int64", Required: true},
				{Name: "expected", Title: "预期余额", Type: "int64"},
			},
		},
		invalidArgs: invalidAssetArgs,
		apply:       adjustAsset,
	},
	{
		spec: gm.Command{
			Name: "item.add", Title: "发放玩家道具", Description: "按道具编号发放普通资源、装备或魂玉。数量须为正整数，装备和魂玉按件入包，不自动穿戴或镶嵌。",
			Scopes: []gm.Scope{gm.Player}, Mode: gm.PerPlayer, NeedApprove: true, Permission: "item.add",
			Params: []gm.Param{
				{Name: "itemID", Title: "道具编号", Type: "int32", Required: true},
				{Name: "count", Title: "发放数量", Type: "int64", Required: true},
			},
		},
		invalidArgs: invalidAssetArgs,
		apply:       addItem,
	},
	{
		spec: gm.Command{
			Name: "item.get", Title: "查询玩家道具数量", Description: "查询普通资源余额或同编号的装备、魂玉总数，包含已穿戴和已镶嵌的实例。",
			Scopes: []gm.Scope{gm.Player}, Mode: gm.PerPlayer, ReadOnly: true, Permission: "item.get",
			Params: []gm.Param{{Name: "itemID", Title: "道具编号", Type: "int32", Required: true}},
		},
		invalidArgs: invalidAssetArgs,
		apply:       getItem,
	},
}

// Commands 按注册顺序提供指令描述副本，避免外部修改玩家的执行规则。
func Commands() []gm.Command {
	out := make([]gm.Command, len(routes))
	for i := range routes {
		out[i] = routes[i].spec.Clone()
	}
	return out
}

// Execute 按玩家执行端实际注册的指令名分发请求。
func Execute(p *player.Player, req Request) Result {
	if p == nil || req.Task == "" {
		return Result{Code: "invalid"}
	}
	name, args, code := gm.Split(req.Line)
	if code != "" {
		return Result{Code: code}
	}
	for i := range routes {
		if routes[i].spec.Name == name {
			return routes[i].execute(p, req, args)
		}
	}
	return Result{Code: "unsupported_command"}
}

// execute 校验本地指令定义和期限，对写指令按执行编号去重并记录原始结果。
func (r *route) execute(p *player.Player, req Request, args []string) Result {
	if req.Scope == "" {
		req.Scope = gm.Player
	}
	if code := r.spec.Validate(req.Scope, args); code != "" {
		if code == "invalid" && r.invalidArgs != nil {
			code = r.invalidArgs(args)
		}
		return Result{Code: code}
	}
	now := time.Now().Unix()
	if req.ExpiresAt != 0 && req.ExpiresAt <= now {
		return Result{Code: "expired"}
	}
	if r.spec.ReadOnly {
		return r.apply(p, req.Task, args)
	}
	if req.ReadOnly {
		return Result{Code: "forbidden"}
	}
	id := req.ExecutionID
	if id == "" {
		// 旧任务每名玩家只有一条执行明细。
		id = req.Task
	}
	// 回执的执行编号将用作玩家文档中的 BSON 字段名。
	if strings.HasPrefix(id, "$") || strings.ContainsAny(id, ".\x00") {
		return Result{Code: "invalid"}
	}
	digest := sha256.Sum256([]byte(req.Task + "\x00" + r.spec.Name + "\x00" + strings.Join(args, "\x00")))
	if receipt, ok := p.GetGMReceipt(id); ok {
		if receipt.Digest != digest {
			return Result{Code: "execution_conflict"}
		}
		return Result{Code: "ok", Output: receipt.Output, WaitForSave: p.IsDirty()}
	}
	revision := p.Revision()
	result := r.apply(p, req.Task, args)
	if result.Code == "ok" {
		p.RecordGMReceipt(id, player.GMReceipt{Digest: digest, Output: result.Output, ExpiresAt: req.ExpiresAt}, now)
		// 已由奖励模块标记的变更与回执共用本次存盘版本。
		if p.Revision() == revision {
			p.MarkDirty()
		}
		result.WaitForSave = true
	}
	return result
}
