package assets

import (
	"math"

	jadeinstance "github.com/gogu-x/gogs/game/play/internal/logic/souljade/instance"
	"github.com/gogu-x/gogs/game/play/internal/player"
	"github.com/gogu-x/gogs/game/play/internal/player/asset"
	"github.com/gogu-x/gogs/game/play/internal/player/equipment"
	"github.com/gogu-x/gogs/game/play/internal/player/souljade"
	"github.com/gogu-x/gogs/glconf"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
	"github.com/gogu-x/tree/tlog"
)

// MaxRewardInstances 限制一次发放中装备和魂玉的实例总数，防止错误数量耗尽内存。
const MaxRewardInstances = 10000

// rewardBatch 在修改玩家数据前汇总普通资源并创建独立的装备和魂玉实例。
type rewardBatch struct {
	normal map[uint64]int64
	equips map[string]*equipment.Item
	jades  map[string]*souljade.Item
}

// collect 按资源类型汇总一条奖励，配置、数量或实例编号异常时拒绝整批发放。
func (b *rewardBatch) collect(itemType, id int32, count int64) pb_common.ErrCode {
	if id <= 0 || count <= 0 {
		return pb_common.ErrCode_PARAM
	}
	if itemType == asset.ItemTypeNormal {
		if b.normal == nil {
			b.normal = make(map[uint64]int64)
		}
		if b.normal[uint64(id)] > math.MaxInt64-count {
			return pb_common.ErrCode_PARAM
		}
		b.normal[uint64(id)] += count
		return pb_common.ErrCode_OK
	}
	if count > int64(MaxRewardInstances-len(b.equips)-len(b.jades)) {
		return pb_common.ErrCode_CONFIG_UNAVAILABLE
	}
	switch itemType {
	case asset.ItemTypeEquipment:
		cfg := glconf.GetBattleEquipCfgNoErr(id)
		if cfg == nil {
			return pb_common.ErrCode_CONFIG_UNAVAILABLE
		}
		if b.equips == nil {
			b.equips = make(map[string]*equipment.Item, count)
		}
		for range count {
			equip := newEquipment(cfg)
			if b.equips[equip.GetID()] != nil {
				return pb_common.ErrCode_INVALID_ITEM_STATE
			}
			b.equips[equip.GetID()] = equip
		}
	case asset.ItemTypeSoulJade:
		if b.jades == nil {
			b.jades = make(map[string]*souljade.Item, count)
		}
		for range count {
			item := jadeinstance.NewItem(id)
			if item == nil {
				return pb_common.ErrCode_CONFIG_UNAVAILABLE
			}
			if b.jades[item.GetID()] != nil {
				return pb_common.ErrCode_INVALID_ITEM_STATE
			}
			b.jades[item.GetID()] = item
		}
	default:
		return pb_common.ErrCode_PARAM
	}
	return pb_common.ErrCode_OK
}

// apply 在玩家 Actor 内先检查实例能否入包，再统一结算普通资源并写入所有实例。
func (b *rewardBatch) apply(p *player.Player, costs map[uint64]int64) pb_common.ErrCode {
	equips, jades := p.GetEquipmentMgr(), p.GetSoulJadeMgr()
	if len(b.equips) > 0 && equips == nil {
		return pb_common.ErrCode_EQUIPMENT_UNAVAILABLE
	}
	if len(b.jades) > 0 && jades == nil {
		return pb_common.ErrCode_LOADOUT_UNAVAILABLE
	}
	for _, equip := range b.equips {
		if !equips.CanAddItem(equip) {
			return pb_common.ErrCode_INVALID_ITEM_STATE
		}
	}
	for _, jade := range b.jades {
		if !jades.CanAddItem(jade) {
			return pb_common.ErrCode_INVALID_ITEM_STATE
		}
	}
	var before, after map[uint64]int64
	if len(costs) > 0 || len(b.normal) > 0 {
		assets := p.GetAssetMgr()
		if assets == nil {
			assets = &asset.Mgr{}
		}
		before = make(map[uint64]int64, len(costs)+len(b.normal))
		for id := range costs {
			before[id] = assets.Get(id)
		}
		for id := range b.normal {
			before[id] = assets.Get(id)
		}
		if !assets.Exchange(costs, b.normal) {
			tlog.Log.Error("[assets/rewardBatch.apply] 普通资源结算失败, costs=%v rewards=%v pid=%v", costs, b.normal, p.GetUID())
			return pb_common.ErrCode_PARAM
		}
		p.SetAssetMgr(assets)
		after = make(map[uint64]int64, len(before))
		for id := range before {
			after[id] = assets.Get(id)
		}
	}
	for _, item := range b.equips {
		equips.AddItem(item)
	}
	for _, item := range b.jades {
		jades.AddItem(item)
	}
	p.MarkDirty()
	tlog.Log.Info("[assets/rewardBatch.apply] 资产结算成功, before=%v after=%v equipmentAdded=%v soulJadeAdded=%v pid=%v",
		before, after, len(b.equips), len(b.jades), p.GetUID())
	return pb_common.ErrCode_OK
}

// GrantRewards 按 ItemCfg.type 发放通用奖励，整批校验通过后再写入玩家数据。
// 普通资源变化由调用方通过 ctl_assets.PushChanges 推送。
func GrantRewards(p *player.Player, rewards []*pb_common.RewardItem) pb_common.ErrCode {
	if p == nil {
		return pb_common.ErrCode_PARAM
	}
	if len(rewards) == 1 {
		return AddItem(p, rewards[0].GetId(), rewards[0].GetCount())
	}
	var batch rewardBatch
	for _, r := range rewards {
		id := r.GetId()
		cfg := glconf.GetItemCfgNoErr(id)
		if cfg == nil {
			tlog.Log.Error("[assets/GrantRewards] 奖励资源配置不存在, id=%v pid=%v", id, p.GetUID())
			return pb_common.ErrCode_CONFIG_UNAVAILABLE
		}
		if code := batch.collect(cfg.GetType(), id, r.GetCount()); code != pb_common.ErrCode_OK {
			tlog.Log.Error("[assets/GrantRewards] 奖励条目无效, id=%v type=%v count=%v code=%v pid=%v", id, cfg.GetType(), r.GetCount(), code, p.GetUID())
			return code
		}
	}
	return batch.apply(p, nil)
}
