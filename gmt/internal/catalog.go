package internal

import (
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/gogu-x/gogs/conf"
	"github.com/gogu-x/gogs/gmt/gm"
)

// localQueries 仅注册由 GMT 自身执行的查询。
var localQueries = []struct {
	gm.Command
	run func(*GMTActor, target) any
}{
	{gm.Command{
		Name: "server.info", Title: "查询区服信息", Description: "查看各区服的开放状态、测试标记和有效节点数。",
		Scopes: []gm.Scope{gm.Server, gm.Global}, Mode: gm.PerServer, ReadOnly: true, Permission: "server.info", Params: []gm.Param{},
	}, (*GMTActor).serverInfo},
	{gm.Command{
		Name: "project.info", Title: "查询项目概况", Description: "统计当前环境管理的区服和有效节点数量。",
		Scopes: []gm.Scope{gm.Global}, Mode: gm.Once, ReadOnly: true, Permission: "project.info", Params: []gm.Param{},
	}, (*GMTActor).projectInfo},
}

// serverInfo 返回一个区服的目录状态和有效节点数。
func (s *GMTActor) serverInfo(row target) any {
	z := s.zones[row.SID]
	keys, _ := s.candidates(row.SID)
	return map[string]any{"name": z.Name, "open": z.Open, "test": z.Test, "nodes": len(keys)}
}

// projectInfo 汇总当前项目的区服和节点数量。
func (s *GMTActor) projectInfo(_ target) any {
	count := 0
	for sid := range s.zones {
		keys, _ := s.candidates(sid)
		count += len(keys)
	}
	return map[string]any{"project": s.project, "environment": conf.Env, "servers": len(s.zones), "nodes": count}
}

// descriptions 从有效节点的签名心跳读取指令描述。同一份目录只解码一次，业务参数留给执行端判断。
func (s *GMTActor) descriptions() map[string]gm.Command {
	out := make(map[string]gm.Command)
	seen := make(map[string]bool)
	for _, n := range s.nodes {
		if !compatible(n) || time.Since(n.seen) > 12*time.Second || s.zones[int(n.presence.GetServer())].ID == 0 {
			continue
		}
		raw := n.presence.GetCommandCatalog()
		if len(raw) == 0 || seen[string(raw)] {
			continue
		}
		seen[string(raw)] = true
		var commands []gm.Command
		if json.Unmarshal(raw, &commands) != nil {
			continue
		}
		for _, cmd := range commands {
			if cmd.Name == "" || (cmd.Mode != gm.PerPlayer && cmd.Mode != gm.PerServer && cmd.Mode != gm.PerNode) {
				continue
			}
			// 同名指令的读写属性或执行粒度不一致时禁止猜测，待节点版本一致后再预览。
			if prev, ok := out[cmd.Name]; ok && (prev.Mode != cmd.Mode || prev.ReadOnly != cmd.ReadOnly || !slices.Equal(prev.Scopes, cmd.Scopes)) {
				out[cmd.Name] = gm.Command{Name: cmd.Name}
				continue
			}
			cmd.Permission, cmd.NeedApprove = cmd.Name, !cmd.ReadOnly
			out[cmd.Name] = cmd
		}
	}
	for _, local := range localQueries {
		out[local.Name] = local.Command
	}
	return out
}

// catalog 展示执行端上报和 GMT 本地可用的指令，不作为远程命令白名单。
func (s *GMTActor) catalog(r *webRequest) response {
	list := make([]gm.Command, 0)
	for _, cmd := range s.descriptions() {
		if cmd.Mode != "" && r.user.allows(cmd.Name) && (!r.approver || cmd.ReadOnly) {
			list = append(list, cmd)
		}
	}
	slices.SortFunc(list, func(a, b gm.Command) int { return strings.Compare(a.Name, b.Name) })
	return response{data: map[string]any{"commands": list, "environment": conf.Env}}
}

// describe 根据执行端上报的描述规划路由。目录外的手动指令按写入预览，最终由目标执行端判断是否注册。
func (s *GMTActor) describe(r *webRequest) (gm.Command, response) {
	in := r.input
	name, args, code := gm.Split(in.Command)
	if code != "" {
		return gm.Command{}, response{code: code, status: 400}
	}
	cmd, known := s.descriptions()[name]
	switch {
	case !known:
		cmd = gm.Command{Name: name, Permission: name, Mode: gm.PerNode, NeedApprove: true}
		if in.Scope == gm.Player {
			cmd.Mode = gm.PerPlayer
		}
	case cmd.Mode == "":
		return gm.Command{}, response{code: "catalog_mismatch", status: 409}
	case !slices.Contains(cmd.Scopes, in.Scope) || (cmd.Mode == gm.PerPlayer) != (in.Scope == gm.Player):
		return gm.Command{}, response{code: "invalid_scope", status: 400}
	}
	if !r.user.allows(name) || r.approver && !cmd.ReadOnly {
		return gm.Command{}, response{code: "forbidden", status: 403}
	}
	if !cmd.ReadOnly && in.Reason == "" {
		return gm.Command{}, response{code: "invalid", status: 400}
	}
	for _, local := range localQueries {
		if local.Name == name {
			if code := local.Validate(in.Scope, args); code != "" {
				return gm.Command{}, response{code: code, status: 400}
			}
		}
	}
	return cmd, response{}
}

// isLocalQuery 判断本次查询是否由 GMT 本地执行。
func isLocalQuery(name string) bool {
	for _, local := range localQueries {
		if local.Name == name {
			return true
		}
	}
	return false
}
