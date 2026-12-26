package internal

import (
	"sort"

	"github.com/gogu-x/gogs/glconf"
	"github.com/gogu-x/gogs/pb/cspb/pb_ladder"
)

// RuleSpec 保存从 LadderRuleCfg 解析出的生效规则参数，缺表时提供与配置表一致的兜底默认值。
type RuleSpec struct {
	SeasonName             string // 默认赛季名称。
	SeasonDays             int32  // 单赛季持续天数。
	InitialScore           int32  // 赛季初始保底积分。
	EloK                   int32  // ELO 算法基准 K 值。
	WinStreakMin           int32  // 触发连胜额外加分的最小连胜场次。
	WinStreakBonus         int32  // 达成连胜门槛时的基础额外加分。
	WinStreakMaxBonus      int32  // 单场连胜额外加分上限。
	CrossSubRealmBonus     int32  // 同大境界下越阶胜出的额外加分。
	TierProtectGames       int32  // 晋升至新大段位后获得的掉段保护场次。
	BreakthroughInheritPct int32  // 赛季内突破至新大境界时的积分继承百分比。
	SeasonResetKeepPct     int32  // 新赛季软重置保留超出基础分部分的百分比。
	ExactMatchSec          int32  // 精准匹配（同小境界）持续秒数。
	BracketExpandSec       int32  // 扩圈匹配（同大境界限分差）持续秒数。
	MatchTimeoutSec        int32  // 匹配超时自动出队提示秒数。
	ExactScoreGap          int32  // 精准匹配阶段允许的最大分差。
	ExpandScoreGap         int32  // 扩圈匹配阶段允许的最大分差。
	RankTopLimit           int32  // 单个赛区排行榜展示人数上限。
	HistoryLimit           int32  // 玩家交锋录保留的最近场次上限。
	ReconnectSec           int32  // 战中掉线重连宽限秒数（超时后自动托管）。
	UnlockRealmID          int32  // 解锁天梯赛所需的最低修炼境界编号。
	BotFillSec             int32  // 等待超过该秒数后从怪物表补充机器人（0 表示不补机器人）。
}

// loadRuleSpec 读取指定模式对应的天梯规则配置（当前 1v1 使用 CfgID=1，未来 3v3/5v5 可配置独立行，缺省回退至 1）。
func loadRuleSpec(mode pb_ladder.LadderMode) RuleSpec {
	cfg := glconf.GetLadderRuleCfgNoErr(int32(mode))
	if cfg == nil {
		cfg = glconf.GetLadderRuleCfgNoErr(1)
	}
	spec := RuleSpec{
		SeasonName:             "问道青云",
		SeasonDays:             28,
		InitialScore:           0,
		EloK:                   24,
		WinStreakMin:           3,
		WinStreakBonus:         4,
		WinStreakMaxBonus:      8,
		CrossSubRealmBonus:     5,
		TierProtectGames:       2,
		BreakthroughInheritPct: 85,
		SeasonResetKeepPct:     40,
		ExactMatchSec:          15,
		BracketExpandSec:       35,
		MatchTimeoutSec:        60,
		ExactScoreGap:          150,
		ExpandScoreGap:         350,
		RankTopLimit:           100,
		HistoryLimit:           20,
		ReconnectSec:           30,
		UnlockRealmID:          1,
		BotFillSec:             25,
	}
	if cfg == nil {
		return spec
	}
	if cfg.SeasonName != "" {
		spec.SeasonName = cfg.SeasonName
	}
	if cfg.SeasonDays > 0 {
		spec.SeasonDays = cfg.SeasonDays
	}
	if cfg.InitialScore >= 0 {
		spec.InitialScore = cfg.InitialScore
	}
	if cfg.EloK > 0 {
		spec.EloK = cfg.EloK
	}
	if cfg.WinStreakMin > 0 {
		spec.WinStreakMin = cfg.WinStreakMin
	}
	if cfg.WinStreakBonus >= 0 {
		spec.WinStreakBonus = cfg.WinStreakBonus
	}
	if cfg.WinStreakMaxBonus >= 0 {
		spec.WinStreakMaxBonus = cfg.WinStreakMaxBonus
	}
	if cfg.CrossSubRealmBonus >= 0 {
		spec.CrossSubRealmBonus = cfg.CrossSubRealmBonus
	}
	if cfg.TierProtectGames >= 0 {
		spec.TierProtectGames = cfg.TierProtectGames
	}
	if cfg.BreakthroughInheritPct > 0 {
		spec.BreakthroughInheritPct = cfg.BreakthroughInheritPct
	}
	if cfg.SeasonResetKeepPct >= 0 {
		spec.SeasonResetKeepPct = cfg.SeasonResetKeepPct
	}
	if cfg.ExactMatchSec > 0 {
		spec.ExactMatchSec = cfg.ExactMatchSec
	}
	if cfg.BracketExpandSec > 0 {
		spec.BracketExpandSec = cfg.BracketExpandSec
	}
	if cfg.MatchTimeoutSec > 0 {
		spec.MatchTimeoutSec = cfg.MatchTimeoutSec
	}
	if cfg.ExactScoreGap > 0 {
		spec.ExactScoreGap = cfg.ExactScoreGap
	}
	if cfg.ExpandScoreGap > 0 {
		spec.ExpandScoreGap = cfg.ExpandScoreGap
	}
	if cfg.RankTopLimit > 0 {
		spec.RankTopLimit = cfg.RankTopLimit
	}
	if cfg.HistoryLimit > 0 {
		spec.HistoryLimit = cfg.HistoryLimit
	}
	if cfg.ReconnectSec >= 0 {
		spec.ReconnectSec = cfg.ReconnectSec
	}
	if cfg.UnlockRealmID > 0 {
		spec.UnlockRealmID = cfg.UnlockRealmID
	}
	if cfg.BotFillSec >= 0 {
		spec.BotFillSec = cfg.BotFillSec
	}
	return spec
}

// botNamePool 保存天梯机器人补位时使用的修仙道号展示名池。
var botNamePool = []string{
	"太虚剑尊", "紫霄仙子", "听雨楼主", "沧澜真人", "寒江独钓",
	"赤焰刀客", "清微道子", "扶摇散修", "九霄剑客", "玄冰真君",
	"青莲居士", "落霞真人", "星河道人", "明月剑首", "灵虚散人",
}

// resolveBracketCfg 按赛区编号返回对应的大境界赛区配置行。
func resolveBracketCfg(bracketID int32) *glconf.LadderBracketCfg {
	return glconf.GetLadderBracketCfgNoErr(bracketID)
}

// pickBotMonster 从既有 BattleMonsterCfg 怪物表中按目标境界与大境界赛区筛选合适的机器人怪物配置。
// 优先选取主怪（CfgID <= 1000）中同小境界的怪物；若无则回退至同大境界主怪，再回退至表内可用主怪。
func pickBotMonster(realmID, bracketID int32, seed int) *glconf.BattleMonsterCfg {
	all := glconf.GetAllBattleMonsterCfg()
	if len(all) == 0 {
		return nil
	}
	sort.Slice(all, func(i, j int) bool {
		return all[i].CfgID < all[j].CfgID
	})

	bracket := resolveBracketCfg(bracketID)
	var exactPrimary []*glconf.BattleMonsterCfg
	var bracketPrimary []*glconf.BattleMonsterCfg
	var fallbackPrimary []*glconf.BattleMonsterCfg
	for _, m := range all {
		if m == nil || m.CfgID <= 0 {
			continue
		}
		isPrimary := m.CfgID <= 1000
		if !isPrimary {
			continue
		}
		fallbackPrimary = append(fallbackPrimary, m)
		if m.CultivationRealmID == realmID {
			exactPrimary = append(exactPrimary, m)
		}
		if bracket != nil && m.CultivationRealmID >= bracket.MinRealmID && m.CultivationRealmID <= bracket.MaxRealmID {
			bracketPrimary = append(bracketPrimary, m)
		}
	}

	pickFrom := func(list []*glconf.BattleMonsterCfg) *glconf.BattleMonsterCfg {
		if len(list) == 0 {
			return nil
		}
		idx := seed % len(list)
		if idx < 0 {
			idx = -idx
		}
		return list[idx]
	}
	if chosen := pickFrom(exactPrimary); chosen != nil {
		return chosen
	}
	if chosen := pickFrom(bracketPrimary); chosen != nil {
		return chosen
	}
	if chosen := pickFrom(fallbackPrimary); chosen != nil {
		return chosen
	}
	return pickFrom(all)
}

// botDisplayName 根据怪物编号与槽位序号生成稳定的机器人道友展示名与外观编号。
func botDisplayName(monsterID int32, slot int) (string, int32) {
	idx := int(monsterID) + slot
	if idx < 0 {
		idx = -idx
	}
	name := botNamePool[idx%len(botNamePool)]
	appearance := int32(0)
	if name == "紫霄仙子" {
		appearance = 1
	}
	return name, appearance
}

// normalizeMode 规范化天梯模式，未指定时默认使用 1v1；返回模式及单方目标人数。
func normalizeMode(mode pb_ladder.LadderMode) (pb_ladder.LadderMode, int, bool) {
	if mode == pb_ladder.LadderMode_LADDER_MODE_UNSPECIFIED {
		return pb_ladder.LadderMode_LADDER_MODE_1V1, 1, true
	}
	switch mode {
	case pb_ladder.LadderMode_LADDER_MODE_1V1:
		return mode, 1, true
	case pb_ladder.LadderMode_LADDER_MODE_3V3:
		return mode, 3, true
	case pb_ladder.LadderMode_LADDER_MODE_5V5:
		return mode, 5, true
	default:
		return pb_ladder.LadderMode_LADDER_MODE_UNSPECIFIED, 0, false
	}
}

// resolveBracketID 按修炼境界编号解析对应的大境界赛区编号。
func resolveBracketID(realmID int32) int32 {
	brackets := glconf.GetAllLadderBracketCfg()
	if len(brackets) == 0 {
		return 1
	}
	sort.Slice(brackets, func(i, j int) bool {
		return brackets[i].Sort < brackets[j].Sort
	})
	for _, b := range brackets {
		if realmID >= b.MinRealmID && realmID <= b.MaxRealmID {
			return b.CfgID
		}
	}
	if realmID > brackets[len(brackets)-1].MaxRealmID {
		return brackets[len(brackets)-1].CfgID
	}
	return brackets[0].CfgID
}

// sortedTiers 返回按 MinScore 升序排列的段位配置列表。
func sortedTiers() []*glconf.LadderTierCfg {
	tiers := glconf.GetAllLadderTierCfg()
	sort.Slice(tiers, func(i, j int) bool {
		if tiers[i].MinScore != tiers[j].MinScore {
			return tiers[i].MinScore < tiers[j].MinScore
		}
		return tiers[i].CfgID < tiers[j].CfgID
	})
	return tiers
}

// resolveTier 按当前积分解析对应的段位配置。
func resolveTier(score int32) *glconf.LadderTierCfg {
	tiers := sortedTiers()
	if len(tiers) == 0 {
		return nil
	}
	best := tiers[0]
	for _, t := range tiers {
		if score >= t.MinScore {
			best = t
		} else {
			break
		}
	}
	return best
}

// resolveMajorTier 按当前积分解析对应的小段位编号与大段位编号，缺表时默认返回 (1, 1)。
func resolveMajorTier(score int32) (tierID int32, majorTier int32) {
	if tier := resolveTier(score); tier != nil {
		mt := tier.MajorTier
		if mt <= 0 {
			mt = 1
		}
		return tier.CfgID, mt
	}
	return 1, 1
}
