package assets

import (
	jadeinstance "github.com/gogu-x/gogs/game/play/internal/logic/souljade/instance"
	"github.com/gogu-x/gogs/game/play/internal/player"
	"github.com/gogu-x/gogs/game/play/internal/player/asset"
	"github.com/gogu-x/gogs/game/play/internal/player/equipment"
	"github.com/gogu-x/gogs/glconf"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
	"github.com/google/uuid"
)

// GetItem 按 ItemCfg 编号查询普通资源余额或拥有的实例总数，已穿戴、已镶嵌的实例也计入。
func GetItem(p *player.Player, id int32) (int64, pb_common.ErrCode) {
	if p == nil || id <= 0 {
		return 0, pb_common.ErrCode_PARAM
	}
	switch glconf.GetItemCfgNoErr(id).GetType() {
	case asset.ItemTypeNormal:
		return p.GetAssetMgr().Get(uint64(id)), pb_common.ErrCode_OK
	case asset.ItemTypeEquipment:
		mgr := p.GetEquipmentMgr()
		if mgr == nil {
			return 0, pb_common.ErrCode_EQUIPMENT_UNAVAILABLE
		}
		return mgr.CountByConfigID(id), pb_common.ErrCode_OK
	case asset.ItemTypeSoulJade:
		mgr := p.GetSoulJadeMgr()
		if mgr == nil {
			return 0, pb_common.ErrCode_LOADOUT_UNAVAILABLE
		}
		return mgr.CountByConfigID(id), pb_common.ErrCode_OK
	default:
		return 0, pb_common.ErrCode_CONFIG_UNAVAILABLE
	}
}

// AddItem 按道具编号发放一种道具，数量型资源和单件实例直接写入对应管理器。
func AddItem(p *player.Player, id int32, count int64) pb_common.ErrCode {
	if id <= 0 {
		return pb_common.ErrCode_PARAM
	}
	return AddItemByConfig(p, glconf.GetItemCfgNoErr(id), count)
}

// AddItemByConfig 复用调用方已校验的道具配置，避免热重载时切换道具类型。
func AddItemByConfig(p *player.Player, cfg *glconf.ItemCfg, count int64) pb_common.ErrCode {
	if cfg == nil {
		return pb_common.ErrCode_CONFIG_UNAVAILABLE
	}
	return addByType(p, cfg.GetType(), cfg.GetCfgID(), count)
}

// addByType 统一处理道具配置和活动奖励快照，发放多件实例时先准备全部实例再入包。
func addByType(p *player.Player, kind, id int32, count int64) pb_common.ErrCode {
	if p == nil || id <= 0 || count <= 0 {
		return pb_common.ErrCode_PARAM
	}
	if kind == asset.ItemTypeNormal {
		return addBalance(p, id, count)
	}
	if count > 1 {
		var batch rewardBatch
		if code := batch.collect(kind, id, count); code != pb_common.ErrCode_OK {
			return code
		}
		return batch.apply(p, nil)
	}
	switch kind {
	case asset.ItemTypeEquipment:
		mgr := p.GetEquipmentMgr()
		if mgr == nil {
			return pb_common.ErrCode_EQUIPMENT_UNAVAILABLE
		}
		cfg := glconf.GetBattleEquipCfgNoErr(id)
		if cfg == nil {
			return pb_common.ErrCode_CONFIG_UNAVAILABLE
		}
		if !mgr.AddItem(newEquipment(cfg)) {
			return pb_common.ErrCode_INVALID_ITEM_STATE
		}
	case asset.ItemTypeSoulJade:
		mgr := p.GetSoulJadeMgr()
		if mgr == nil {
			return pb_common.ErrCode_LOADOUT_UNAVAILABLE
		}
		jade := jadeinstance.NewItem(id)
		if jade == nil {
			return pb_common.ErrCode_CONFIG_UNAVAILABLE
		}
		if !mgr.AddItem(jade) {
			return pb_common.ErrCode_INVALID_ITEM_STATE
		}
	default:
		return pb_common.ErrCode_PARAM
	}
	p.MarkDirty()
	return pb_common.ErrCode_OK
}

// newEquipment 按配置生成未穿戴的装备，单件和批量发放共用初始属性。
func newEquipment(cfg *glconf.BattleEquipCfg) *equipment.Item {
	return &equipment.Item{
		ID: uuid.NewString(), ConfigID: cfg.GetCfgID(), Slot: cfg.GetSlot(),
		Level: cfg.GetInitialLevel(), RefineLevel: cfg.GetInitialRefineLevel(),
	}
}
