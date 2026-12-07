package souljade

import (
	"sort"

	"github.com/gogu-x/gogs/game/play/internal/player/attr"
	"github.com/gogu-x/gogs/glconf"
	"github.com/gogu-x/gogs/pb/cspb/pb_souljade"
)

// BuildData 把魂玉实例、词条、槽位和已镶嵌魂玉的属性词条汇总转换为协议数据，玩家没有魂玉数据或配置缺失时返回 nil。
func BuildData(p Player) *pb_souljade.RoleSoulJadeData {
	config := glconf.GetSoulJadeInit()
	mgr := p.GetSoulJadeMgr()
	if mgr == nil || config == nil {
		return nil
	}
	items := mgr.GetItems()
	keys := make([]string, 0, len(items))
	for key := range items {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	viewItems := make([]*pb_souljade.SoulJadeItem, 0, len(items))
	for _, key := range keys {
		item := items[key]
		if !ValidItem(item) {
			continue
		}
		affixes := make([]*pb_souljade.SoulJadeAffix, 0, len(item.GetAffixes()))
		for _, affix := range item.GetAffixes() {
			affixes = append(affixes, &pb_souljade.SoulJadeAffix{Attribute: affix.GetAttribute(), Permille: affix.GetPermille()})
		}
		var candidates []int32
		for _, candidate := range glconf.GetSoulJadeRefinePool(item.GetLevel()) {
			candidates = append(candidates, candidate.GetID())
		}
		viewItems = append(viewItems, &pb_souljade.SoulJadeItem{InstanceId: key, ConfigId: item.GetConfigID(), Level: item.GetLevel(), Affixes: affixes, RefineAttributes: candidates})
	}
	slots := mgr.GetSlots()
	character, _ := p.GetRoleMgr().GetCharacter()
	viewSlots := make([]*pb_souljade.SoulJadeSlot, 0, config.GetSoulJadeSlotCount())
	for slot := int32(1); slot <= config.GetSoulJadeSlotCount(); slot++ {
		viewSlots = append(viewSlots, &pb_souljade.SoulJadeSlot{Slot: slot, InstanceId: slots[slot]})
	}
	return &pb_souljade.RoleSoulJadeData{Items: viewItems, Slots: viewSlots, Buffs: p.GetAttrMgr().TotalsOf(attr.KindSoulJade), RoleId: character.GetID()}
}
