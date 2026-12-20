// Package instance 提供发放与养成共用的魂玉实例规则。
package instance

import (
	"slices"

	"github.com/gogu-x/gogs/game/play/internal/player/souljade"
	"github.com/gogu-x/gogs/glconf"
	"github.com/google/uuid"
)

const (
	BranchIndex = 1 // 第二格仅供本玉的分支选择。
	BranchLevel = 5 // 允许选择分支的最低等级。
)

// IsBranch 判断指定编号是否为本玉绑定的、可用的分支词条。
func IsBranch(cfg *glconf.SoulJadeCfg, id int32) bool {
	return cfg.GetInnateEffectID() > 0 && id > 0 && (id == cfg.GetBranchA() || id == cfg.GetBranchB()) &&
		glconf.GetValidSoulJadeEffectAffix(id).GetPool() == glconf.SoulJadePoolBranch
}

// validEffect 仅对原版可洗出的十二种特效保留任意位置的读档兼容，新增特效必须满足位置限制。
func validEffect(cfg *glconf.SoulJadeCfg, effect *glconf.SoulJadeEffectAffixCfg, index int, level int32) bool {
	if effect == nil {
		return false
	}
	id := effect.GetCfgID()
	if cfg.GetInnateEffectID() == 0 || (id >= 1001 && id <= 1012) {
		return true
	}
	if index == BranchIndex {
		return level >= BranchLevel && IsBranch(cfg, id)
	}
	return index > BranchIndex && (effect.GetPool() == glconf.SoulJadePoolSolo || effect.GetPool() == glconf.SoulJadePoolTeam)
}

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
	cfg := glconf.GetSoulJadeCfgNoErr(item.GetConfigID())
	if item == nil || cfg == nil || (cfg.GetInnateEffectID() != 0 && glconf.GetValidBattlePassive(cfg.GetInnateEffectID()) == nil) {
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
	for i, affix := range affixes {
		attribute, value := affix.GetAttribute(), affix.GetPermille()
		if affix == nil || seen[attribute] {
			return false
		}
		if effect := glconf.GetSoulJadeEffectAffixCfgNoErr(attribute); effect != nil {
			if value != 0 || !validEffect(cfg, glconf.GetValidSoulJadeEffectAffix(attribute), i, item.GetLevel()) {
				return false
			}
		} else if !slices.Contains(allowed, attribute) || value <= 0 || value > level.GetRefineMaxPermille() {
			return false
		}
		seen[attribute] = true
	}
	return true
}
