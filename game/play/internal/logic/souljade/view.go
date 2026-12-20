package souljade

import (
	"github.com/gogu-x/gogs/game/play/internal/logic/loadout"
	"github.com/gogu-x/gogs/game/play/internal/player"
	"github.com/gogu-x/gogs/game/play/internal/player/souljade"
	"github.com/gogu-x/gogs/glconf"
	"github.com/gogu-x/gogs/pb/cspb/pb_souljade"
)

// BuildData 把魂玉实例、词条、槽位和已镶嵌魂玉的属性词条汇总转换为协议数据，玩家没有魂玉数据或配置缺失时返回 nil。
func BuildData(p *player.Player) *pb_souljade.RoleSoulJadeData {
	config := glconf.GetSoulJadeInit()
	mgr := p.GetSoulJadeMgr()
	if mgr == nil || config == nil {
		return nil
	}
	character, _ := p.GetRoleMgr().GetCharacter()
	return &pb_souljade.RoleSoulJadeData{
		Items: packItems(mgr), Slots: mgr.PackSlots(config.GetSoulJadeSlotCount()),
		Buffs: loadout.PackBuffs(BattleBonuses(p).Buffs), RoleId: character.GetID(),
	}
}

// packItems 按实例编号排序，组装有效魂玉的展示数据。
func packItems(mgr *souljade.Mgr) []*pb_souljade.SoulJadeItem {
	keys := mgr.SortedItemIDs()
	viewItems := make([]*pb_souljade.SoulJadeItem, 0, len(keys))
	for _, key := range keys {
		item := mgr.Item(key)
		if !validItem(item) {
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
		viewItems = append(viewItems, &pb_souljade.SoulJadeItem{
			InstanceId: key, ConfigId: item.GetConfigID(), Level: item.GetLevel(), Affixes: affixes, RefineAttributes: candidates,
		})
	}
	return viewItems
}
