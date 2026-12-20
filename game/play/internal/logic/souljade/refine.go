package souljade

import (
	"crypto/rand"
	"fmt"
	"io"
	"math/big"

	"github.com/gogu-x/gogs/def"
	"github.com/gogu-x/gogs/game/play/internal/logic/souljade/instance"
	"github.com/gogu-x/gogs/game/play/internal/logic/task"
	"github.com/gogu-x/gogs/game/play/internal/player"
	"github.com/gogu-x/gogs/game/play/internal/player/souljade"
	"github.com/gogu-x/gogs/glconf"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
)

// 洗练操作与 RefineRoleSoulJadeReq.refine_action 对应。
const (
	refineDirect int32 = iota
	refinePreview
	refineAccept
	refineKeep
)

// RefineOptions 区分分支选择、按池洗练和候选确认，零值兼容旧客户端。
type RefineOptions struct {
	BranchID int32
	Pool     int32
	Action   int32
}

// valid 检查不同操作的字段组合，确认时必须携带生成候选时已消费的材料编号。
func (opts RefineOptions) valid(material string) bool {
	if opts.Pool < refineAll || opts.Pool > refineTeam || opts.BranchID < 0 {
		return false
	}
	if opts.BranchID != 0 {
		return opts.Action == refineDirect && opts.Pool == refineAll && material == ""
	}
	switch opts.Action {
	case refineDirect:
		return true
	case refinePreview:
		return material != ""
	case refineAccept, refineKeep:
		return material != "" && opts.Pool == refineAll
	default:
		return false
	}
}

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

// chooseBranch 仅在第二格与请求的原词条一致时允许免费切换，不消耗材料、不计洗练任务。
func chooseBranch(p *player.Player, item *souljade.Item, index int, branchID int32) pb_common.ErrCode {
	cfg := glconf.GetSoulJadeCfgNoErr(item.GetConfigID())
	if index != instance.BranchIndex || item.GetLevel() < instance.BranchLevel || !instance.IsBranch(cfg, branchID) {
		return pb_common.ErrCode_INVALID_ITEM_STATE
	}
	if item.GetAffixes()[index].GetAttribute() == branchID {
		return pb_common.ErrCode_OK
	}
	updated := item.DeepCopy()
	updated.ReplaceAffix(index, &souljade.Affix{Attribute: branchID})
	if !validItem(updated) {
		return pb_common.ErrCode_INVALID_ITEM_STATE
	}
	item.SetAffixes(updated.GetAffixes())
	p.MarkDirty()
	return pb_common.ErrCode_OK
}

// Refine 按当前词条位的默认范围洗练，兼容旧调用方。
func Refine(p *player.Player, target, material string, attribute int32) pb_common.ErrCode {
	return RefineWithOptions(p, target, material, attribute, RefineOptions{})
}

// confirmRefinement 用原词条和已消费的材料实例核对同一次洗练，只能接受服务端保存的候选或保留原词条。
func confirmRefinement(p *player.Player, item *souljade.Item, index int, material string, accept bool) pb_common.ErrCode {
	if item.GetPendingAffix() == nil || item.GetPendingMaterialID() != material ||
		item.GetPendingAttribute() != item.GetAffixes()[index].GetAttribute() {
		return pb_common.ErrCode_INVALID_ITEM_STATE
	}
	if accept {
		// 读档或配置热更后重新校验。候选已失效时仍可保留原词条。
		updated := item.DeepCopy()
		updated.ReplaceAffix(index, updated.GetPendingAffix())
		if !validItem(updated) {
			return pb_common.ErrCode_CONFIG_UNAVAILABLE
		}
		item.SetAffixes(updated.GetAffixes())
	}
	item.ClearPendingRefinement()
	p.MarkDirty()
	return pb_common.ErrCode_OK
}

// RefineWithOptions 处理分支选择、按范围洗练和候选确认。只有抽取成功才消耗材料和推进任务。
func RefineWithOptions(
	p *player.Player,
	target, material string,
	attribute int32,
	opts RefineOptions,
) pb_common.ErrCode {
	if !opts.valid(material) {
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
	index := souljade.AffixIndex(item, attribute)
	if index < 0 {
		return pb_common.ErrCode_INVALID_ITEM_STATE
	}
	if opts.Action == refineAccept || opts.Action == refineKeep {
		return confirmRefinement(p, item, index, material, opts.Action == refineAccept)
	}
	if item.GetPendingAffix() != nil {
		return pb_common.ErrCode_INVALID_ITEM_STATE
	}
	if opts.BranchID != 0 {
		return chooseBranch(p, item, index, opts.BranchID)
	}
	if index == instance.BranchIndex && glconf.GetSoulJadeCfgNoErr(item.GetConfigID()).GetInnateEffectID() > 0 {
		return pb_common.ErrCode_INVALID_ITEM_STATE
	}
	if opts.Pool >= refineSolo && !allowCommonEffects(item, index) {
		return pb_common.ErrCode_INVALID_ITEM_STATE
	}
	materialItem := mgr.Item(material)
	if materialItem == nil {
		return pb_common.ErrCode_ITEM_NOT_OWNED
	}
	if target == material || !validItem(materialItem) || materialItem.GetPendingAffix() != nil || souljade.IsEquipped(mgr, material) {
		return pb_common.ErrCode_INVALID_ITEM_STATE
	}
	candidates := refinePool(item, index, opts.Pool)
	if len(candidates) == 0 {
		return pb_common.ErrCode_CONFIG_UNAVAILABLE
	}
	replacement, err := RollRefineAffix(candidates, glconf.GetValidSoulJadeLevel(item.GetLevel()), rand.Reader)
	if err != nil {
		return pb_common.ErrCode_AFFIX_GENERATION_FAILED
	}

	// 先在副本上替换，结果合法后才写回，保证失败时数据不变
	updated := item.DeepCopy()
	updated.ReplaceAffix(index, replacement)
	if !validItem(updated) {
		return pb_common.ErrCode_CONFIG_UNAVAILABLE
	}

	if opts.Action == refinePreview {
		mgr.StageRefinement(target, material, attribute, replacement)
	} else {
		mgr.ApplyRefinement(target, material, updated.GetAffixes())
	}
	p.MarkDirty()
	task.Publish(p, task.Event{Goal: def.TaskRefineSoulJade, Count: 1})
	return pb_common.ErrCode_OK
}
