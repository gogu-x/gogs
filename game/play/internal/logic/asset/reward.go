package asset

import (
	"math"

	"github.com/gogu-x/gogs/game/play/internal/player"
	"github.com/gogu-x/gogs/game/play/internal/player/asset"
	"github.com/gogu-x/gogs/game/play/internal/player/equipment"
	"github.com/gogu-x/gogs/glconf"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
	"github.com/gogu-x/tree/tlog"
	"github.com/google/uuid"
)

// maxRewardEquipments 是单次发放装备实例数量的上限，防止配置错误生成过多实例。
const maxRewardEquipments = 10000

// rewardBatch 汇总一次发放中的普通资源数量和待加入背包的装备实例。
type rewardBatch struct {
	normal map[uint64]int64  // 普通资源编号到累计数量。
	items  []*equipment.Item // 待加入的装备实例。
}

// newRewardBatch 创建空的奖励汇总。
func newRewardBatch() *rewardBatch {
	return &rewardBatch{normal: make(map[uint64]int64)}
}

// addItem 追加一件待发放的装备实例。
func (b *rewardBatch) addItem(item *equipment.Item) {
	b.items = append(b.items, item)
}

// collect 按资源类型把一条奖励计入汇总，编号、数量、类型无效或数量溢出时返回错误码，不修改玩家数据。
func (b *rewardBatch) collect(itemType, id int32, count int64) pb_common.ErrCode {
	if id <= 0 || count <= 0 {
		return pb_common.ErrCode_PARAM
	}
	switch itemType {
	case asset.ItemTypeNormal:
		if b.normal[uint64(id)] > math.MaxInt64-count {
			return pb_common.ErrCode_PARAM
		}
		b.normal[uint64(id)] += count
	case asset.ItemTypeEquipment:
		if count > int64(maxRewardEquipments-len(b.items)) {
			return pb_common.ErrCode_CONFIG_UNAVAILABLE
		}
		cfg := glconf.GetBattleEquipCfgNoErr(id)
		if cfg == nil {
			return pb_common.ErrCode_CONFIG_UNAVAILABLE
		}
		for i := int64(0); i < count; i++ {
			b.addItem(&equipment.Item{
				ID: uuid.NewString(), ConfigID: id, Slot: cfg.GetSlot(),
				Level: cfg.GetInitialLevel(), RefineLevel: cfg.GetInitialRefineLevel(),
			})
		}
	default:
		return pb_common.ErrCode_PARAM
	}
	return pb_common.ErrCode_OK
}

// GrantRewards 按 ItemCfg.type 发放通用奖励，先校验全部条目再统一写入普通资源和装备；任一条目无效时不修改玩家数据。
// 发放成功后标记存盘，资源变化由调用方通过 ctl_assets.PushChanges 推送。
func GrantRewards(p *player.Player, rewards []*pb_common.RewardItem) pb_common.ErrCode {
	uid := p.GetUID()
	batch := newRewardBatch()
	for _, r := range rewards {
		id := r.GetId()
		cfg := glconf.GetItemCfgNoErr(id)
		if cfg == nil {
			tlog.Log.Error("[asset/GrantRewards] 奖励资源配置不存在, id=%v pid=%v", id, uid)
			return pb_common.ErrCode_CONFIG_UNAVAILABLE
		}
		if code := batch.collect(cfg.GetType(), id, r.GetCount()); code != pb_common.ErrCode_OK {
			tlog.Log.Error("[asset/GrantRewards] 奖励条目无效, id=%v type=%v count=%v code=%v pid=%v", id, cfg.GetType(), r.GetCount(), code, uid)
			return code
		}
	}
	mgr := p.GetEquipmentMgr()
	if len(batch.items) > 0 && mgr == nil {
		tlog.Log.Error("[asset/GrantRewards] 装备模块不可用, pid=%v", uid)
		return pb_common.ErrCode_EQUIPMENT_UNAVAILABLE
	}
	assets := p.GetAssetMgr()
	if assets == nil {
		assets = &asset.Mgr{}
	}
	before := make(map[uint64]int64, len(batch.normal))
	for id := range batch.normal {
		before[id] = assets.Get(id)
	}
	if !assets.Exchange(nil, batch.normal) {
		tlog.Log.Error("[asset/GrantRewards] 普通资源发放失败, rewards=%v pid=%v", batch.normal, uid)
		return pb_common.ErrCode_PARAM
	}
	p.SetAssetMgr(assets)
	for _, item := range batch.items {
		mgr.AddItem(item)
	}
	p.MarkDirty()
	after := make(map[uint64]int64, len(before))
	for id := range before {
		after[id] = assets.Get(id)
	}
	tlog.Log.Info("[asset/GrantRewards] 奖励发放成功, before=%v after=%v equipmentAdded=%v pid=%v", before, after, len(batch.items), uid)
	return pb_common.ErrCode_OK
}
