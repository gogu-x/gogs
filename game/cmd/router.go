package cmd

import (
	"slices"
	"time"

	"github.com/gogu-x/gogs/conf"
	"github.com/gogu-x/gogs/def"
	"github.com/gogu-x/gogs/game/play"
	"github.com/gogu-x/gogs/gmt/gm"
	"github.com/gogu-x/gogs/ipb"
	"github.com/gogu-x/gogs/pb/sspb"
	"github.com/gogu-x/tree"
	"google.golang.org/protobuf/proto"
)

type commandReply func(code, output string)

type commandRoute struct {
	gm.Command
	handle func(*GMActor, tree.Context, *sspb.GMCommand, []string, commandReply)
}

// gameRoutes 由玩家模块和区服执行端各自注册，路由与心跳使用同一份描述。
var gameRoutes = registerCommands()

// registerCommands 只为玩家模块已经实现的指令接入网关转发。
func registerCommands() []commandRoute {
	var routes []commandRoute
	for _, spec := range play.GMCommands() {
		routes = append(routes, commandRoute{spec, (*GMActor).deliverPlayer})
	}
	return append(routes, serverRoutes...)
}

// Commands 返回本节点所有实际可执行的指令副本。
func Commands() []gm.Command {
	out := make([]gm.Command, len(gameRoutes))
	for i, route := range gameRoutes {
		out[i] = route.Command.Clone()
	}
	return out
}

// validateCommand 按本机注册校验执行目标、版本和读写权限，旧版仅兼容正 UID 的玩家指令。
func validateCommand(cmd *sspb.GMCommand, now int64) (commandRoute, []string, string) {
	if cmd.GetTask() == "" {
		return commandRoute{}, nil, "invalid"
	}
	scope := gm.Scope(cmd.GetScope())
	legacy := scope == ""
	if legacy {
		if cmd.GetUID() == 0 || cmd.GetExecutionId() != "" || cmd.GetEnvironment() != "" ||
			cmd.GetCatalogVersion() != "" || cmd.GetExpiresAt() != 0 || cmd.GetRequireAuthority() {
			return commandRoute{}, nil, "invalid_target"
		}
		scope = gm.Player
	} else {
		if cmd.GetEnvironment() == "" || cmd.GetEnvironment() != conf.Env {
			return commandRoute{}, nil, "environment_mismatch"
		}
		if cmd.GetCatalogVersion() != gm.CatalogVersion {
			return commandRoute{}, nil, "catalog_mismatch"
		}
		if cmd.GetExpiresAt() <= now {
			return commandRoute{}, nil, "expired"
		}
	}
	name, args, code := gm.Split(cmd.GetLine())
	if code != "" {
		return commandRoute{}, nil, code
	}
	for _, route := range gameRoutes {
		if route.Name != name {
			continue
		}
		if route.Mode == gm.PerPlayer {
			// 玩家模块自行校验参数，保留各业务的具体错误码。
			if !slices.Contains(route.Scopes, scope) {
				return commandRoute{}, nil, "invalid_scope"
			}
		} else if code := route.Validate(scope, args); code != "" {
			return commandRoute{}, nil, code
		}
		if cmd.GetReadOnly() && !route.ReadOnly {
			return commandRoute{}, nil, "forbidden"
		}
		if (route.Mode == gm.PerPlayer) != (cmd.GetUID() != 0) ||
			!legacy && cmd.GetExecutionId() != gm.ExecutionID(cmd.GetTask(), route.Mode, conf.ServerID, conf.NodeId, cmd.GetUID()) {
			return commandRoute{}, nil, "invalid_target"
		}
		if cmd.GetRequireAuthority() != (route.Mode == gm.PerServer) || cmd.GetRequireAuthority() && !conf.GMT.Authority {
			return commandRoute{}, nil, "not_authority"
		}
		return route, args, ""
	}
	return commandRoute{}, nil, "unsupported_command"
}

// dispatch 在本机注册的处理函数中执行，玩家写入由玩家模块随存档记录回执。
func (a *GMActor) dispatch(ctx tree.Context, cmd *sspb.GMCommand, reply commandReply) {
	route, args, code := validateCommand(cmd, time.Now().Unix())
	if code != "" {
		reply(code, "")
		return
	}
	if !route.ReadOnly && route.Mode != gm.PerPlayer {
		reply = a.beginWrite(cmd, reply)
		if reply == nil {
			return
		}
	}
	route.handle(a, ctx, cmd, args, reply)
}

// deliverPlayer 经本机网关向目标玩家投递指令。
func (*GMActor) deliverPlayer(ctx tree.Context, cmd *sspb.GMCommand, _ []string, reply commandReply) {
	forwardCommand(ctx, def.GameGate, &ipb.DeliverToPlayer{UID: cmd.GetUID(), Payload: cmd}, reply)
}

// forwardCommand 等待业务 Actor 的真实执行结果，未能确认时交由 GMT 核实。
func forwardCommand(ctx tree.Context, actor string, payload any, reply commandReply) {
	pid, ok := ctx.Lookup(actor)
	if !ok {
		reply("retry", "")
		return
	}
	ctx.RequestCallback(pid, payload, func(_ tree.Context, v any, err error) {
		result, ok := v.(*sspb.GMExecuteAck)
		if !ok || err != nil || result.GetCode() == "" {
			reply("retry", "")
			return
		}
		reply(result.GetCode(), result.GetOutput())
	})
}

type writeResult struct {
	command      *sspb.GMCommand
	waiting      []commandReply
	code, output string
}

// beginWrite 合并同一执行编号的并发写请求，并在有效期内复用已完成的结果。
func (a *GMActor) beginWrite(cmd *sspb.GMCommand, reply commandReply) commandReply {
	id := cmd.GetExecutionId()
	if entry := a.writes[id]; entry != nil {
		if !proto.Equal(entry.command, cmd) {
			reply("conflict", "")
		} else if entry.code != "" {
			reply(entry.code, entry.output)
		} else {
			entry.waiting = append(entry.waiting, reply)
		}
		return nil
	}
	entry := &writeResult{command: cmd, waiting: []commandReply{reply}}
	a.writes[id] = entry
	return func(code, output string) {
		entry.code, entry.output = code, output
		for _, done := range entry.waiting {
			done(code, output)
		}
		entry.waiting = nil
	}
}
