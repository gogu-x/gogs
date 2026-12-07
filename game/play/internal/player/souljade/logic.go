package souljade

import (
	"crypto/rand"

	"github.com/gogu-x/gogs/game/play/internal/player/attr"

	"github.com/gogu-x/gogs/glconf"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
)

// fillAffixes 按等级配置的属性池顺序补齐魂玉缺少的词条，返回词条数是否达到配置数量。
func fillAffixes(item *Item, level *glconf.SoulJadeLevelCfg) bool {
	used := make(map[int32]bool)
	for _, affix := range item.GetAffixes() {
		used[affix.GetAttribute()] = true
	}
	for _, attribute := range level.GetAllowedAttributes() {
		if len(item.GetAffixes()) >= int(level.GetAffixCount()) {
			break
		}
		if !used[attribute] {
			item.AddAffix(&Affix{Attribute: attribute, Permille: level.GetNewAffixPermille()})
			used[attribute] = true
		}
	}
	return len(item.GetAffixes()) == int(level.GetAffixCount())
}

// Change 把魂玉实例放入指定槽位，instanceID 为空时卸下该槽位，调用前须由 ctl 完成校验。
func Change(p Player, slot int32, instanceID string) {
	mgr := p.GetSoulJadeMgr()
	slots := mgr.GetSlots()
	if slots == nil {
		slots = make(map[int32]string)
		mgr.SetSlots(slots)
	}
	attrs := p.GetAttrMgr()
	attrs.Remove(source(slots[slot]))
	if instanceID == "" {
		delete(slots, slot)
	} else {
		slots[slot] = instanceID
		attrs.Set(source(instanceID), ItemBuffs(mgr.GetItems()[instanceID]))
	}
	p.MarkDirty()
}

// Upgrade 把魂玉升到下一级并扣除公共资源中的玉髓，调用前须由 ctl 完成校验。
// 升级后的词条数值超出配置上限时返回 CONFIG_UNAVAILABLE，此时数据保持不变。
func Upgrade(p Player, instanceID string) pb_common.ErrCode {
	mgr := p.GetSoulJadeMgr()
	item := mgr.GetItems()[instanceID]
	next := glconf.GetNextSoulJadeLevel(item.GetLevel())
	cost := UpgradeCost(item)

	// 先在副本上计算，结果合法后才写回，保证失败时数据不变
	updated := item.DeepCopy()
	updated.SetLevel(next.GetCfgID())
	for _, affix := range updated.GetAffixes() {
		if glconf.GetSoulJadeEffectAffixCfgNoErr(affix.GetAttribute()) != nil {
			continue
		}
		value := int64(affix.GetPermille()) + int64(next.GetUpgradePermille())
		if value > int64(next.GetRefineMaxPermille()) {
			return pb_common.ErrCode_CONFIG_UNAVAILABLE
		}
		affix.SetPermille(int32(value))
	}
	if !fillAffixes(updated, next) || !ValidItem(updated) {
		return pb_common.ErrCode_CONFIG_UNAVAILABLE
	}

	item.SetLevel(updated.GetLevel())
	item.SetAffixes(updated.GetAffixes())
	p.GetAssetMgr().Del(EssenceItemID(), cost)
	syncEquipped(p, instanceID)
	p.MarkDirty()
	return pb_common.ErrCode_OK
}

// Refine 消耗材料魂玉，随机替换目标魂玉的指定词条，调用前须由 ctl 完成校验。
// 随机失败或结果不符合配置时返回错误码，此时数据保持不变。
func Refine(p Player, target, material string, attribute int32) pb_common.ErrCode {
	mgr := p.GetSoulJadeMgr()
	items := mgr.GetItems()
	item := items[target]
	index := AffixIndex(item, attribute)
	replacement, err := RollRefineAffix(RefinePool(item, attribute), glconf.GetValidSoulJadeLevel(item.GetLevel()), rand.Reader)
	if err != nil {
		return pb_common.ErrCode_AFFIX_GENERATION_FAILED
	}

	// 先在副本上替换，结果合法后才写回，保证失败时数据不变
	updated := item.DeepCopy()
	updated.GetAffixes()[index] = replacement
	if !ValidItem(updated) {
		return pb_common.ErrCode_CONFIG_UNAVAILABLE
	}

	item.SetAffixes(updated.GetAffixes())
	delete(items, material)
	syncEquipped(p, target)
	p.MarkDirty()
	return pb_common.ErrCode_OK
}

// RebuildAttrs 按当前镶嵌的魂玉重建全部魂玉属性词条，玩家加载时调用；同一定义的魂玉只计算一次。
func RebuildAttrs(p Player) {
	attrs := p.GetAttrMgr()
	attrs.RemoveKind(attr.KindSoulJade)
	config := glconf.GetSoulJadeInit()
	mgr := p.GetSoulJadeMgr()
	if mgr == nil || config == nil {
		return
	}
	items, slots := mgr.GetItems(), mgr.GetSlots()
	seen := make(map[int32]bool)
	for slot := int32(1); slot <= config.GetSoulJadeSlotCount(); slot++ {
		item := items[slots[slot]]
		if !ValidItem(item) || seen[item.GetConfigID()] {
			continue
		}
		seen[item.GetConfigID()] = true
		attrs.Set(source(item.GetID()), ItemBuffs(item))
	}
}

// syncEquipped 在魂玉词条变化后刷新该魂玉的属性词条，魂玉未镶嵌时不做处理。
func syncEquipped(p Player, instanceID string) {
	if IsEquipped(p.GetSoulJadeMgr(), instanceID) {
		p.GetAttrMgr().Set(source(instanceID), ItemBuffs(p.GetSoulJadeMgr().GetItems()[instanceID]))
	}
}

// source 返回魂玉实例对应的属性词条来源。
func source(instanceID string) attr.Source {
	return attr.Source{Kind: attr.KindSoulJade, ID: instanceID}
}
