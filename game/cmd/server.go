package cmd

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gogu-x/gogs/conf"
	"github.com/gogu-x/gogs/def"
	"github.com/gogu-x/gogs/glconf"
	"github.com/gogu-x/gogs/gmt/gm"
	"github.com/gogu-x/gogs/ipb"
	"github.com/gogu-x/gogs/pb/sspb"
	"github.com/gogu-x/tree"
	"github.com/gogu-x/tree/tlog"
)

var reloadTables = []string{
	glconf.ItemCfgKey, glconf.EquipmentSlotCfgKey, glconf.BattleEquipCfgKey, glconf.BattleStatusCfgKey, glconf.ActvOnlineCfgKey,
}

// serverRoutes 在执行端绑定区服和节点指令的描述与处理方法。
var serverRoutes = []commandRoute{
	{
		Command: gm.Command{
			Name: "server.online", Title: "实时查询在线人数", Description: "逐节点读取当前网关会话数，缺少回执时仅汇总已确认的节点。",
			Scopes: []gm.Scope{gm.Server, gm.Global}, Mode: gm.PerNode, ReadOnly: true, Permission: "server.online", Params: []gm.Param{},
		},
		handle: (*GMActor).online,
	},
	{
		Command: gm.Command{
			Name: "config.reload", Title: "重载配置表", Description: "逐节点重新加载一张配置表。支持 " + strings.Join(reloadTables, "、") + "。",
			Scopes: []gm.Scope{gm.Server, gm.Global}, Mode: gm.PerNode, NeedApprove: true, Permission: "config.reload",
			Params: []gm.Param{{Name: "table", Title: "配置表名", Type: "string", Required: true}},
		},
		handle: (*GMActor).reload,
	},
	{
		Command: gm.Command{
			Name: "actv.open", Title: "开启当期区服活动", Description: "仅由指定主节点补开当前有效轮次，不提前开启或重复创建。",
			Scopes: []gm.Scope{gm.Server, gm.Global}, Mode: gm.PerServer, NeedApprove: true, Permission: "actv.open",
			Params: []gm.Param{{Name: "activityID", Title: "活动配置编号", Type: "int32", Required: true}},
		},
		handle: (*GMActor).openActivity,
	},
}

// online 每次主动请求本机网关当前会话数，由 GMT 按节点汇总。
func (*GMActor) online(ctx tree.Context, _ *sspb.GMCommand, _ []string, reply commandReply) {
	gate, ok := ctx.Lookup(def.GameGate)
	if !ok {
		reply("retry", "")
		return
	}
	ctx.RequestCallback(gate, &ipb.GMOnline{}, func(_ tree.Context, v any, err error) {
		state, ok := v.(*ipb.GMOnline)
		if !ok || state == nil || err != nil {
			reply("retry", "")
			return
		}
		reply("ok", strconv.FormatUint(uint64(state.Count), 10))
	})
}

// openActivity 转交活动 Actor 检查当期实例并存盘。
func (*GMActor) openActivity(ctx tree.Context, cmd *sspb.GMCommand, args []string, reply commandReply) {
	id, err := strconv.ParseInt(args[0], 10, 32)
	if err != nil || id <= 0 {
		reply("invalid", "")
		return
	}
	forwardCommand(ctx, def.ActorActv, &ipb.GMOpenActv{ConfigID: int32(id), ExpiresAt: cmd.GetExpiresAt()}, reply)
}

type reloadRequest struct {
	table     string
	expiresAt int64
	reply     commandReply
}

// reload 仅允许重载本节点明确支持的配置表。
func (a *GMActor) reload(_ tree.Context, cmd *sspb.GMCommand, args []string, reply commandReply) {
	if !slices.Contains(reloadTables, args[0]) {
		reply("invalid_table", "")
		return
	}
	select {
	case a.reloads <- reloadRequest{table: args[0], expiresAt: cmd.GetExpiresAt(), reply: reply}:
	default:
		reply("busy", "")
	}
}

// reloadTable 复用启动时的配置库连接信息和单表加载回调。
func reloadTable(name string) error {
	return glconf.LoadConfs([]string{name}, conf.GconfDbUri, conf.GconfDb, true)
}

// runReloads 串行加载配置，结果投回管理 Actor 处理，避免阻塞心跳和其他指令。
func runReloads(ctx context.Context, pid tree.PID, queue <-chan reloadRequest, load func(string) error) {
	for {
		select {
		case <-ctx.Done():
			return
		case job := <-queue:
			if ctx.Err() != nil {
				return
			}
			code := "ok"
			if time.Now().Unix() >= job.expiresAt {
				code = "expired"
			} else if err := load(job.table); err != nil {
				tlog.Error("[cmd/runReloads] 重载配置失败, table=%v err=%v", job.table, err)
				code = "reload_failed"
			}
			if !tree.SendCallback(pid, func(tree.Context, any, error) {
				job.reply(code, job.table)
			}, nil, nil) {
				return
			}
		}
	}
}
