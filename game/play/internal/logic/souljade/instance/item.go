// Package instance 提供发放与养成共用的魂玉实例规则。
package instance

import (
	"slices"

	"github.com/gogu-x/gogs/game/play/internal/logic/loadout"
	"github.com/gogu-x/gogs/game/play/internal/player/souljade"
	"github.com/gogu-x/gogs/glconf"
	"github.com/google/uuid"
)

// NewItem 按首个正等级和配置的初始主词条创建未镶嵌的魂玉，配置无效时返回 nil。
func NewItem(configID int32) *souljade.Item {
	cfg := glconf.GetSoulJadeCfgNoErr(configID)
	if configID <= 0 || cfg == nil || !glconf.IsSoulJadeAttribute(cfg.GetInitialAttribute()) || cfg.GetInitialPermille() <= 0 {
		return nil
	}
	level := glconf.GetNextSoulJadeLevel(0)
	if level == nil {
		return nil
	}
	item := &souljade.Item{
		ConfigID: configID,
		Level:    level.GetCfgID(),
		Affixes:  []*souljade.Affix{{Attribute: cfg.GetInitialAttribute(), Permille: cfg.GetInitialPermille()}},
	}
	if !ValidItem(item) {
		return nil
	}
	item.SetID(uuid.NewString())
	return item
}

// ValidItem 判断魂玉实例的定义、等级和词条是否符合当前配置。
func ValidItem(item *souljade.Item) bool {
	cfg := glconf.GetSoulJadeCfgNoErr(item.GetConfigID())
	if item == nil || cfg == nil {
		return false
	}
	if cfg.GetInnateEffectID() != 0 && !loadout.ValidSkill(glconf.GetSoulJadeSkillID(item.GetConfigID(), item.GetLevel()), item.GetLevel(), glconf.SkillPassive) {
		return false
	}
	level := glconf.GetValidSoulJadeLevel(item.GetLevel())
	if level == nil {
		return false
	}
	affixes := item.GetAffixes()
	// 等级只限制可洗出的词条总数，升级后仍可只保留首条。
	if len(affixes) == 0 || len(affixes) > int(level.GetAffixCount()) {
		return false
	}
	allowed := level.GetAllowedAttributes()
	seen := make(map[int32]bool)
	for _, affix := range affixes {
		attribute, value := affix.GetAttribute(), affix.GetPermille()
		if affix == nil || seen[attribute] || !slices.Contains(allowed, attribute) ||
			value <= 0 || int64(value) > int64(level.GetRefineMaxPermille())*glconf.SoulJadeAffixScale(attribute) {
			return false
		}
		seen[attribute] = true
	}
	return true
}
