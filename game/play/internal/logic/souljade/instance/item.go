// Package instance 提供发放与养成共用的魂玉实例规则。
package instance

import (
	"slices"

	"github.com/gogu-x/gogs/game/play/internal/player/souljade"
	"github.com/gogu-x/gogs/glconf"
	"github.com/google/uuid"
)

// NewItem 按首个正等级和配置的初始主词条创建未镶嵌的魂玉，配置无效时返回 nil。
func NewItem(configID int32) *souljade.Item {
	cfg := glconf.GetSoulJadeCfgNoErr(configID)
	if configID <= 0 || cfg == nil || cfg.GetInitialAttribute() <= 0 || cfg.GetInitialPermille() <= 0 {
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
	if item == nil || glconf.GetSoulJadeCfgNoErr(item.GetConfigID()) == nil {
		return false
	}
	level := glconf.GetValidSoulJadeLevel(item.GetLevel())
	if level == nil {
		return false
	}
	affixes := item.GetAffixes()
	if len(affixes) != int(level.GetAffixCount()) {
		return false
	}
	allowed := level.GetAllowedAttributes()
	seen := make(map[int32]bool)
	for _, affix := range affixes {
		attribute, value := affix.GetAttribute(), affix.GetPermille()
		if affix == nil || seen[attribute] {
			return false
		}
		if effect := glconf.GetSoulJadeEffectAffixCfgNoErr(attribute); effect != nil {
			if glconf.GetValidSoulJadeEffectAffix(attribute) == nil || value != 0 {
				return false
			}
		} else if !slices.Contains(allowed, attribute) || value <= 0 || value > level.GetRefineMaxPermille() {
			return false
		}
		seen[attribute] = true
	}
	return true
}
