package souljade

import (
	"crypto/rand"
	"fmt"
	"io"
	"math/big"

	"github.com/gogu-x/gogs/def"
	"github.com/gogu-x/gogs/game/play/internal/logic/task"
	"github.com/gogu-x/gogs/game/play/internal/player"
	"github.com/gogu-x/gogs/game/play/internal/player/souljade"
	"github.com/gogu-x/gogs/glconf"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
)

// RollRefineAffix 按权重从候选项中抽取一个词条，并在等级配置范围内随机数值。
func RollRefineAffix(candidates []glconf.SoulJadeRefineCandidate, level *glconf.SoulJadeLevelCfg, source io.Reader) (*souljade.Affix, error) {
	var total int64
	for _, candidate := range candidates {
		total += candidate.GetWeight()
	}
	if total <= 0 {
		return nil, fmt.Errorf("invalid affix weight")
	}
	draw, err := rand.Int(source, big.NewInt(total))
	if err != nil {
		return nil, err
	}
	choice := draw.Int64()
	selected := 0
	for i, candidate := range candidates {
		if choice < candidate.GetWeight() {
			selected = i
			break
		}
		choice -= candidate.GetWeight()
	}
	candidate := candidates[selected]
	value := int32(0)
	if !candidate.GetEffect() {
		minimum, maximum := level.GetRefineMinPermille(), level.GetRefineMaxPermille()
		if minimum <= 0 || maximum < minimum {
			return nil, fmt.Errorf("invalid affix range")
		}
		roll, err := rand.Int(source, big.NewInt(int64(maximum)-int64(minimum)+1))
		if err != nil {
			return nil, err
		}
		value = minimum + int32(roll.Int64())
	}
	return &souljade.Affix{Attribute: candidate.GetID(), Permille: value}, nil
}

// Refine 消耗材料魂玉，随机替换目标魂玉的指定词条。
// 随机失败或结果不符合配置时返回错误码，此时数据保持不变。
func Refine(
	p *player.Player,
	target, material string,
	attribute int32,
) pb_common.ErrCode {
	mgr := p.GetSoulJadeMgr()
	if mgr == nil {
		return pb_common.ErrCode_LOADOUT_UNAVAILABLE
	}
	item, materialItem := mgr.Item(target), mgr.Item(material)
	if item == nil || materialItem == nil {
		return pb_common.ErrCode_ITEM_NOT_OWNED
	}
	if target == material || !validItem(item) || !validItem(materialItem) {
		return pb_common.ErrCode_INVALID_ITEM_STATE
	}
	if souljade.IsEquipped(mgr, material) {
		return pb_common.ErrCode_INVALID_ITEM_STATE
	}
	index := souljade.AffixIndex(item, attribute)
	if index < 0 {
		return pb_common.ErrCode_INVALID_ITEM_STATE
	}
	pool := refinePool(item, attribute)
	if len(pool) == 0 {
		return pb_common.ErrCode_CONFIG_UNAVAILABLE
	}
	replacement, err := RollRefineAffix(pool, glconf.GetValidSoulJadeLevel(item.GetLevel()), rand.Reader)
	if err != nil {
		return pb_common.ErrCode_AFFIX_GENERATION_FAILED
	}

	// 先在副本上替换，结果合法后才写回，保证失败时数据不变
	updated := item.DeepCopy()
	updated.ReplaceAffix(index, replacement)
	if !validItem(updated) {
		return pb_common.ErrCode_CONFIG_UNAVAILABLE
	}

	mgr.ApplyRefinement(target, material, updated.GetAffixes())
	syncEquipped(p, target)
	p.MarkDirty()
	task.Publish(p, task.Event{Goal: def.TaskRefineSoulJade, Count: 1})
	return pb_common.ErrCode_OK
}
