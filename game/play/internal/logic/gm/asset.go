package gm

import (
	"fmt"
	"strconv"

	"github.com/gogu-x/gogs/game/play/internal/logic/assets"
	"github.com/gogu-x/gogs/game/play/internal/player"
	"github.com/gogu-x/gogs/game/play/internal/player/asset"
	"github.com/gogu-x/gogs/glconf"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
	"github.com/gogu-x/tree/tlog"
)

// maxAssetDelta 限制单次 GM 操作的普通资源数量。
const maxAssetDelta = 100_000_000

// invalidAssetArgs 为道具和资源指令区分非法编号与其他参数错误。
func invalidAssetArgs(args []string) string {
	if len(args) >= 1 && len(args) <= 3 {
		if id, err := strconv.ParseInt(args[0], 10, 32); err != nil || id <= 0 {
			return "invalid_item"
		}
	}
	return "invalid"
}

// adjustAsset 校验资源类型和预期余额，再通过资源管理器一次性增减。
func adjustAsset(p *player.Player, task string, args []string) Result {
	raw, _ := strconv.ParseInt(args[0], 10, 32)
	if raw <= 0 {
		return Result{Code: "invalid_item"}
	}
	delta, _ := strconv.ParseInt(args[1], 10, 64)
	if delta == 0 || delta > maxAssetDelta || delta < -maxAssetDelta {
		return Result{Code: "invalid"}
	}
	id := int32(raw)
	before, code := assets.Get(p, id)
	if code != pb_common.ErrCode_OK {
		return Result{Code: "invalid_item"}
	}
	if len(args) == 3 {
		expected, _ := strconv.ParseInt(args[2], 10, 64)
		if before != expected {
			return Result{Code: "conflict", Output: strconv.FormatInt(before, 10)}
		}
	}
	if delta < 0 {
		if !p.GetAssetMgr().Exchange(map[uint64]int64{uint64(id): -delta}, nil) {
			return Result{Code: "invalid_balance"}
		}
	} else if assets.Add(p, id, delta) != pb_common.ErrCode_OK {
		return Result{Code: "invalid_balance"}
	}
	after := p.GetAssetMgr().Get(uint64(id))
	tlog.Info("[gm/adjustAsset] 调整资源, task=%v item=%v before=%v after=%v pid=%v",
		task, id, before, after, p.GetUID())
	return Result{Code: "ok", Output: strconv.FormatInt(after, 10), AssetsChanged: true}
}

// getItem 读取玩家持有数量，查询不修改存档或消耗待推送的资源变化。
func getItem(p *player.Player, _ string, args []string) Result {
	raw, _ := strconv.ParseInt(args[0], 10, 32)
	count, code := assets.GetItem(p, int32(raw))
	switch code {
	case pb_common.ErrCode_OK:
		return Result{Code: "ok", Output: strconv.FormatInt(count, 10)}
	case pb_common.ErrCode_EQUIPMENT_UNAVAILABLE, pb_common.ErrCode_LOADOUT_UNAVAILABLE:
		return Result{Code: "unavailable", Output: "玩家的装备或魂玉数据不可用"}
	default:
		return Result{Code: "invalid_item"}
	}
}

// addItem 校验发放数量，交由通用奖励模块按道具配置入账或创建独立实例。
func addItem(p *player.Player, task string, args []string) Result {
	raw, _ := strconv.ParseInt(args[0], 10, 32)
	count, _ := strconv.ParseInt(args[1], 10, 64)
	cfg := glconf.GetItemCfgNoErr(int32(raw))
	if raw <= 0 || cfg == nil {
		return Result{Code: "invalid_item"}
	}
	normal := cfg.GetType() == asset.ItemTypeNormal
	if count <= 0 || count > maxAssetDelta || (!normal && count > assets.MaxRewardInstances) {
		return Result{Code: "invalid", Output: "发放数量必须为正整数，普通资源最多 1 亿，装备或魂玉最多 1 万。"}
	}
	code := assets.AddItemByConfig(p, cfg, count)
	tlog.Info("[gm/addItem] 发放道具, task=%v item=%v count=%v code=%v pid=%v", task, raw, count, code, p.GetUID())
	switch code {
	case pb_common.ErrCode_OK:
		return Result{Code: "ok", Output: fmt.Sprintf("已发放 %s（%d）× %d", cfg.GetName(), raw, count), AssetsChanged: normal}
	case pb_common.ErrCode_EQUIPMENT_UNAVAILABLE, pb_common.ErrCode_LOADOUT_UNAVAILABLE:
		return Result{Code: "unavailable", Output: "玩家的装备或魂玉数据不可用"}
	case pb_common.ErrCode_PARAM:
		if normal {
			return Result{Code: "invalid_balance", Output: "发放后资源余额超出有效范围"}
		}
	}
	return Result{Code: "invalid_item", Output: "道具类型或实例配置无效"}
}
