package internal

import (
	"math"
	"sort"
	"time"

	"github.com/gogu-x/gogs/pb/cspb/pb_battle"
	"github.com/gogu-x/gogs/pb/cspb/pb_ladder"
)

// rankBucketKey 标识一个独立排行榜分桶（跨服模式下 ServerScope=0，单服模式下为区服 ID；MajorTier=0 表示总榜，>0 表示对应大段位榜）。
type rankBucketKey struct {
	Mode        pb_ladder.LadderMode // 对战模式。
	ServerScope uint32               // 榜单隔离区服 ID（0 表示跨服共享）。
	MajorTier   int32                // 大段位筛选编号（0 表示全段位总榜，1..6 表示对应大段位榜）。
}

// rankTable 维护指定分桶下的有序排行榜和 O(1) 排名索引。
type rankTable struct {
	ordered []*PlayerDoc     // 按榜单优先级降序排列的玩家档案列表。
	rankBy  map[uint64]int32 // 玩家 UID 到实时名次（从 1 开始）的映射。
}

// rebuildRankTable 根据当前档案列表重建指定分桶的有序排行榜。
func rebuildRankTable(docs []*PlayerDoc) *rankTable {
	sorted := make([]*PlayerDoc, 0, len(docs))
	for _, d := range docs {
		if d != nil {
			sorted = append(sorted, d)
		}
	}
	sort.Slice(sorted, func(i, j int) bool {
		a, b := sorted[i], sorted[j]
		if a.Score != b.Score {
			return a.Score > b.Score
		}
		if a.PeakScore != b.PeakScore {
			return a.PeakScore > b.PeakScore
		}
		if a.Wins != b.Wins {
			return a.Wins > b.Wins
		}
		if a.UpdatedAt != b.UpdatedAt {
			return a.UpdatedAt < b.UpdatedAt
		}
		return a.UID < b.UID
	})
	rankBy := make(map[uint64]int32, len(sorted))
	for i, d := range sorted {
		rankBy[d.UID] = int32(i + 1)
	}
	return &rankTable{
		ordered: sorted,
		rankBy:  rankBy,
	}
}

// rankOf 查询指定玩家在当前分桶排行榜中的实时名次，未上榜返回 0。
func (rt *rankTable) rankOf(uid uint64) int32 {
	if rt == nil {
		return 0
	}
	return rt.rankBy[uid]
}

// topEntries 按上限截取前 limit 名榜单条目并转换为客户端协议切片。
func (rt *rankTable) topEntries(limit int32) []*pb_ladder.LadderRankEntry {
	if rt == nil || len(rt.ordered) == 0 {
		return nil
	}
	n := len(rt.ordered)
	if limit > 0 && int(limit) < n {
		n = int(limit)
	}
	out := make([]*pb_ladder.LadderRankEntry, 0, n)
	for i := 0; i < n; i++ {
		d := rt.ordered[i]
		out = append(out, &pb_ladder.LadderRankEntry{
			Rank:           int32(i + 1),
			Uid:            d.UID,
			OriginServerId: d.OriginServerID,
			Name:           d.Name,
			RealmId:        d.RealmID,
			AppearanceId:   d.AppearanceID,
			Score:          d.Score,
			WinRatePct:     d.WinRatePct(),
		})
	}
	return out
}

// SettleParticipantOutput 保存单名玩家在一次对局结算后的明细结果。
type SettleParticipantOutput struct {
	UID    uint64                            // 参战玩家 UID。
	Detail *pb_ladder.LadderSettlementDetail // 下发给该玩家的个人结算明细。
	Record MatchRecordDoc                    // 写入该玩家交锋录的持久化记录。
}

// ComputeMatchSettlement 对双阵营（1v1 / 3v3 / 5v5）执行权威 ELO、连胜、同大境越阶与大段位掉段保护结算。
// 该函数直接更新传入的 PlayerDoc 内存状态并生成各玩家的交锋录和结算明细。
func ComputeMatchSettlement(
	matchID string,
	battleID string,
	mode pb_ladder.LadderMode,
	attackers []*PlayerDoc,
	defenders []*PlayerDoc,
	outcome pb_battle.BattleOutcome,
	rounds int32,
	rule RuleSpec,
	now time.Time,
) map[uint64]*SettleParticipantOutput {
	atkAvgScore, atkMaxRealm := teamStats(attackers, rule.InitialScore)
	defAvgScore, defMaxRealm := teamStats(defenders, rule.InitialScore)

	atkSnapshots := buildMemberSnapshots(attackers)
	defSnapshots := buildMemberSnapshots(defenders)

	results := make(map[uint64]*SettleParticipantOutput, len(attackers)+len(defenders))
	settleSide := func(side []*PlayerDoc, ownAvg int32, oppAvg int32, oppMaxRealm int32, ownTeam pb_battle.BattleTeam, allies, opps []MatchMemberDoc) {
		for _, p := range side {
			// 机器人（UID == 0）仅参与阵营均分与交锋录快照，不参与个人积分写盘与结果生成。
			if p == nil || p.UID == 0 {
				continue
			}
			win := (ownTeam == pb_battle.BattleTeam_BATTLE_TEAM_ATTACKER && outcome == pb_battle.BattleOutcome_BATTLE_OUTCOME_ATTACKER_WIN) ||
				(ownTeam == pb_battle.BattleTeam_BATTLE_TEAM_DEFENDER && outcome == pb_battle.BattleOutcome_BATTLE_OUTCOME_DEFENDER_WIN)
			draw := outcome == pb_battle.BattleOutcome_BATTLE_OUTCOME_DRAW || outcome == pb_battle.BattleOutcome_BATTLE_OUTCOME_UNSPECIFIED

			before := p.Score
			oldTier := resolveTier(before)
			expected := 1.0 / (1.0 + math.Pow(10.0, float64(oppAvg-ownAvg)/400.0))

			var baseDelta, streakBonus, crossBonus int32
			protectTriggered := false

			if draw {
				p.WinStreak = 0
				baseDelta = 0
			} else if win {
				p.Wins++
				p.WinStreak++
				baseDelta = int32(math.Round(float64(rule.EloK) * (1.0 - expected)))
				if baseDelta < 12 {
					baseDelta = 12
				}
				if p.WinStreak >= rule.WinStreakMin {
					bonus := rule.WinStreakBonus + (p.WinStreak-rule.WinStreakMin)*2
					if bonus > rule.WinStreakMaxBonus {
						bonus = rule.WinStreakMaxBonus
					}
					streakBonus = bonus
				}
				if oppMaxRealm > p.RealmID {
					crossBonus = rule.CrossSubRealmBonus
				}
				p.Score = before + baseDelta + streakBonus + crossBonus
				if p.Score > p.PeakScore {
					p.PeakScore = p.Score
				}
			} else {
				p.Losses++
				p.WinStreak = 0
				loss := int32(math.Round(float64(rule.EloK) * expected))
				if loss < 10 {
					loss = 10
				}
				baseDelta = -loss
				candidate := before + baseDelta
				if p.ProtectGamesLeft > 0 && oldTier != nil && candidate < oldTier.MinScore {
					p.ProtectGamesLeft--
					protectTriggered = true
					p.Score = oldTier.MinScore
				} else {
					if candidate < rule.InitialScore {
						candidate = rule.InitialScore
					}
					p.Score = candidate
				}
			}

			newTier := resolveTier(p.Score)
			promoted := oldTier != nil && newTier != nil && newTier.CfgID > oldTier.CfgID
			if promoted && newTier.MajorTier > oldTier.MajorTier {
				p.ProtectGamesLeft = rule.TierProtectGames
			}

			// 过滤出除自己之外的队友摘要，1v1 时 allies 列表为空。
			otherAllies := make([]MatchMemberDoc, 0, len(allies))
			for _, a := range allies {
				if a.UID != p.UID {
					otherAllies = append(otherAllies, a)
				}
			}
			rec := MatchRecordDoc{
				MatchID:         matchID,
				Mode:            int32(mode),
				Victory:         win,
				Draw:            draw,
				ScoreDelta:      p.Score - before,
				StreakBonus:     streakBonus,
				CrossRealmBonus: crossBonus,
				Rounds:          rounds,
				FinishedUnix:    now.Unix(),
				Allies:          otherAllies,
				Opponents:       opps,
			}
			p.History = append([]MatchRecordDoc{rec}, p.History...)
			if rule.HistoryLimit > 0 && len(p.History) > int(rule.HistoryLimit) {
				p.History = p.History[:rule.HistoryLimit]
			}
			p.MarkDirty(now)

			var newTierID int32
			if newTier != nil {
				newTierID = newTier.CfgID
			}
			recProto := rec.ToProto()
			results[p.UID] = &SettleParticipantOutput{
				UID:    p.UID,
				Record: rec,
				Detail: &pb_ladder.LadderSettlementDetail{
					MatchId:          matchID,
					BattleId:         battleID,
					Mode:             mode,
					Victory:          win,
					Draw:             draw,
					ScoreBefore:      before,
					ScoreAfter:       p.Score,
					BaseDelta:        baseDelta,
					StreakBonus:      streakBonus,
					CrossRealmBonus:  crossBonus,
					ProtectTriggered: protectTriggered,
					TierPromoted:     promoted,
					NewTierId:        newTierID,
					Rounds:           rounds,
					Allies:           recProto.GetAllies(),
					Opponents:        recProto.GetOpponents(),
				},
			}
		}
	}

	settleSide(attackers, atkAvgScore, defAvgScore, defMaxRealm, pb_battle.BattleTeam_BATTLE_TEAM_ATTACKER, atkSnapshots, defSnapshots)
	settleSide(defenders, defAvgScore, atkAvgScore, atkMaxRealm, pb_battle.BattleTeam_BATTLE_TEAM_DEFENDER, defSnapshots, atkSnapshots)
	return results
}

// teamStats 统计单支阵营的平均天梯积分与最高修炼小境界编号（用于 ELO 与越阶计算）。
func teamStats(side []*PlayerDoc, fallbackScore int32) (avgScore int32, maxRealm int32) {
	if len(side) == 0 {
		return fallbackScore, 0
	}
	var sum int64
	var count int64
	for _, p := range side {
		if p == nil {
			continue
		}
		sum += int64(p.Score)
		count++
		if p.RealmID > maxRealm {
			maxRealm = p.RealmID
		}
	}
	if count == 0 {
		return fallbackScore, maxRealm
	}
	return int32(math.Round(float64(sum) / float64(count))), maxRealm
}

// buildMemberSnapshots 将阵营成员档案提取为交锋录用的精简快照切片。
func buildMemberSnapshots(side []*PlayerDoc) []MatchMemberDoc {
	out := make([]MatchMemberDoc, 0, len(side))
	for _, p := range side {
		if p == nil {
			continue
		}
		out = append(out, MatchMemberDoc{
			UID:          p.UID,
			Name:         p.Name,
			RealmID:      p.RealmID,
			AppearanceID: p.AppearanceID,
			Score:        p.Score,
			IsBot:        p.UID == 0,
		})
	}
	return out
}
