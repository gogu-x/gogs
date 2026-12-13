package ctl_gm

import (
	"encoding/json"
	"strconv"

	"github.com/gogu-x/gogs/game/play/internal/core"
	"github.com/gogu-x/gogs/game/play/internal/ctl/ctl_assets"
	"github.com/gogu-x/gogs/game/play/internal/player"
	"github.com/gogu-x/gogs/game/play/internal/player/asset"
	"github.com/gogu-x/gogs/glconf"
	"github.com/gogu-x/gogs/pb/sspb"
	"github.com/gogu-x/tree/tlog"
)

// playerInfo 查询当前玩家的基础信息。
func playerInfo(p *player.Player, _ string, args []string) *sspb.GMExecuteAck {
	if len(args) != 0 {
		return &sspb.GMExecuteAck{Code: "invalid"}
	}
	data, err := json.Marshal(map[string]any{"uid": p.GetUID(), "name": p.Name, "level": p.Level})
	if err != nil {
		return &sspb.GMExecuteAck{Code: "internal"}
	}
	return &sspb.GMExecuteAck{Code: "ok", Output: string(data)}
}

// adjustAsset 校验资源及可选预期余额，在玩家协程内执行增减。
func adjustAsset(p *player.Player, task string, args []string) *sspb.GMExecuteAck {
	if len(args) != 2 && len(args) != 3 {
		return &sspb.GMExecuteAck{Code: "invalid"}
	}
	raw, err := strconv.ParseInt(args[0], 10, 32)
	if err != nil || raw <= 0 {
		return &sspb.GMExecuteAck{Code: "invalid_item"}
	}
	id := int32(raw)
	delta, err := strconv.ParseInt(args[1], 10, 64)
	if err != nil || delta == 0 || delta > 100000000 || delta < -100000000 {
		return &sspb.GMExecuteAck{Code: "invalid"}
	}
	if glconf.GetItemCfgNoErr(id).GetType() != asset.ItemTypeNormal {
		return &sspb.GMExecuteAck{Code: "invalid_item"}
	}
	mgr := p.GetAssetMgr()
	key := uint64(id)
	before := mgr.Get(key)
	if len(args) == 3 {
		expected, err := strconv.ParseInt(args[2], 10, 64)
		if err != nil {
			return &sspb.GMExecuteAck{Code: "invalid"}
		}
		if before != expected {
			return &sspb.GMExecuteAck{Code: "conflict", Output: strconv.FormatInt(before, 10)}
		}
	}
	var cost, gain map[uint64]int64
	if delta < 0 {
		cost = map[uint64]int64{key: -delta}
	} else {
		gain = map[uint64]int64{key: delta}
	}
	if !mgr.Exchange(cost, gain) {
		return &sspb.GMExecuteAck{Code: "invalid_balance"}
	}
	after := mgr.Get(key)
	p.MarkDirty()
	tlog.Info("[ctl_gm/adjustAsset] 调整资源, task=%v item=%v before=%v after=%v pid=%v",
		task, id, before, after, p.GetUID())
	return &sspb.GMExecuteAck{Code: "ok", Output: strconv.FormatInt(after, 10)}
}

// afterAdjustAsset 向在线玩家推送变更并等待存盘后回复。
func afterAdjustAsset(ctx *core.Context, reply *sspb.GMExecuteAck) {
	if ctx.SessionActive() {
		ctl_assets.PushChanges(ctx)
	}
	ctx.ReplyAfterSave(reply)
}
