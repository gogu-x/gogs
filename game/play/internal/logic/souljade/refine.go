package souljade

import (
	"crypto/rand"
	"fmt"
	"io"
	"math"
	"math/big"

	"github.com/gogu-x/gogs/def"
	"github.com/gogu-x/gogs/game/play/internal/logic/task"
	"github.com/gogu-x/gogs/game/play/internal/player"
	"github.com/gogu-x/gogs/game/play/internal/player/souljade"
	"github.com/gogu-x/gogs/glconf"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
)

// RefineOptions 用于拒绝请求中指定的范围、特效或操作。
type RefineOptions struct {
	BranchID int32
	Pool     int32
	Action   int32
}

// RollRefineAffix 按权重从候选项中抽取一个词条，并在等级配置范围内随机数值。
func RollRefineAffix(candidates []glconf.SoulJadeRefineCandidate, level *glconf.SoulJadeLevelCfg, source io.Reader) (*souljade.Affix, error) {
	var total int64
	for _, candidate := range candidates {
		if !glconf.IsSoulJadeAttribute(candidate.GetID()) || candidate.GetWeight() <= 0 {
			return nil, fmt.Errorf("invalid affix %d", candidate.GetID())
		}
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
	minimum, maximum := level.GetRefineMinPermille(), level.GetRefineMaxPermille()
	scale := glconf.SoulJadeAffixScale(candidate.GetID())
	if minimum <= 0 || maximum < minimum || int64(maximum)*scale > math.MaxInt32 {
		return nil, fmt.Errorf("invalid affix range")
	}
	roll, err := rand.Int(source, big.NewInt(int64(maximum)-int64(minimum)+1))
	if err != nil {
		return nil, err
	}
	value := (int64(minimum) + roll.Int64()) * scale
	return &souljade.Affix{Attribute: candidate.GetID(), Permille: int32(value)}, nil
}

// Refine 只允许全随机洗练，禁止指定词条编号。
func Refine(p *player.Player, target, material string, attribute int32) pb_common.ErrCode {
	return RefineWithOptions(p, target, material, attribute, RefineOptions{})
}

// refinedAffixes 在副本上追加或重置一个词条，校验失败时不改变原魂玉。
func refinedAffixes(item *souljade.Item, index int, candidate *souljade.Affix) []*souljade.Affix {
	updated := item.DeepCopy()
	if index == len(updated.GetAffixes()) {
		updated.AddAffix(candidate)
	} else {
		updated.ReplaceAffix(index, candidate)
	}
	if !validItem(updated) {
		return nil
	}
	return updated.GetAffixes()
}

// rollRefinement 从有候选的位置中等概率抽取一处，再按该位置的配置权重抽取词条。
func rollRefinement(item *souljade.Item, source io.Reader) ([]*souljade.Affix, pb_common.ErrCode) {
	type slot struct {
		index      int
		candidates []glconf.SoulJadeRefineCandidate
	}
	var slots []slot
	for index := range refineSlotCount(item) {
		if candidates := refinePool(item, index); len(candidates) > 0 {
			slots = append(slots, slot{index: index, candidates: candidates})
		}
	}
	if len(slots) == 0 {
		return nil, pb_common.ErrCode_CONFIG_UNAVAILABLE
	}
	draw, err := rand.Int(source, big.NewInt(int64(len(slots))))
	if err != nil {
		return nil, pb_common.ErrCode_AFFIX_GENERATION_FAILED
	}
	selected := slots[draw.Int64()]
	affix, err := RollRefineAffix(selected.candidates, glconf.GetValidSoulJadeLevel(item.GetLevel()), source)
	if err != nil {
		return nil, pb_common.ErrCode_AFFIX_GENERATION_FAILED
	}
	affixes := refinedAffixes(item, selected.index, affix)
	if affixes == nil {
		return nil, pb_common.ErrCode_CONFIG_UNAVAILABLE
	}
	return affixes, pb_common.ErrCode_OK
}

// RefineWithOptions 随机新增或重置一条词条，抽取成功时扣除材料、立即生效并推进任务。
func RefineWithOptions(
	p *player.Player,
	target, material string,
	attribute int32,
	opts RefineOptions,
) pb_common.ErrCode {
	if material == "" || attribute != 0 || opts != (RefineOptions{}) {
		return pb_common.ErrCode_PARAM
	}
	mgr := p.GetSoulJadeMgr()
	if mgr == nil {
		return pb_common.ErrCode_LOADOUT_UNAVAILABLE
	}
	item := mgr.Item(target)
	if item == nil {
		return pb_common.ErrCode_ITEM_NOT_OWNED
	}
	if !validItem(item) {
		return pb_common.ErrCode_INVALID_ITEM_STATE
	}
	materialItem := mgr.Item(material)
	if materialItem == nil {
		return pb_common.ErrCode_ITEM_NOT_OWNED
	}
	if target == material || !validItem(materialItem) || souljade.IsEquipped(mgr, material) {
		return pb_common.ErrCode_INVALID_ITEM_STATE
	}
	affixes, code := rollRefinement(item, rand.Reader)
	if code != pb_common.ErrCode_OK {
		return code
	}
	mgr.ApplyRefinement(target, material, affixes)
	p.MarkDirty()
	task.Publish(p, task.Event{Goal: def.TaskRefineSoulJade, Count: 1})
	return pb_common.ErrCode_OK
}
