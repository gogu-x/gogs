package internal

import (
	"fmt"
	"slices"
	"time"

	"github.com/gogu-x/gogs/pb/cspb/pb_ladder"
)

// currentSeasonDocID 是当前生效赛季文档在 MongoDB 中的固定主键。
const currentSeasonDocID = "current"

// SeasonDoc 持久化保存当前天梯赛季元信息。
type SeasonDoc struct {
	ID         string `bson:"_id"`         // MongoDB 文档主键，固定为 current。
	SeasonID   int32  `bson:"season_id"`   // 当前赛季序号（从 1 递增）。
	SeasonName string `bson:"season_name"` // 当前赛季展示名称。
	StartUnix  int64  `bson:"start_unix"`  // 当前赛季开始时间戳（秒）。
	EndUnix    int64  `bson:"end_unix"`    // 当前赛季结束时间戳（秒）。

	Dirty    bool   `bson:"-"` // 内存脏标记，为真时需要异步落盘。
	revision uint64 `bson:"-"` // 内存递增版本号，用于存盘回执比对防覆盖。
}

// MarkDirty 标记赛季文档已变更并递增内存版本号。
func (s *SeasonDoc) MarkDirty() {
	if s != nil {
		s.Dirty = true
		s.revision++
	}
}

// Clone 深拷贝赛季文档以生成安全的异步存盘快照。
func (s *SeasonDoc) Clone() *SeasonDoc {
	if s == nil {
		return nil
	}
	cp := *s
	cp.Dirty = false
	return &cp
}

// MatchMemberDoc 保存交锋录中单名参战成员的持久化快照。
type MatchMemberDoc struct {
	UID          uint64 `bson:"uid"`           // 参战玩家 UID（机器人为 0）。
	Name         string `bson:"name"`          // 参战时玩家或机器人昵称。
	RealmID      int32  `bson:"realm_id"`      // 参战时修炼境界编号。
	AppearanceID int32  `bson:"appearance_id"` // 参战时角色外观编号。
	Score        int32  `bson:"score"`         // 参战时天梯积分。
	IsBot        bool   `bson:"is_bot"`        // 是否为怪物表补位机器人。
}

// MatchRecordDoc 保存玩家近期交锋录单条记录（兼容 1v1 及 3v3/5v5 双方数组）。
type MatchRecordDoc struct {
	MatchID         string           `bson:"match_id"`            // 对局唯一编号。
	Mode            int32            `bson:"mode"`                // 对战模式枚举值（1/3/5）。
	Victory         bool             `bson:"victory"`             // 本方是否获胜。
	Draw            bool             `bson:"draw"`                // 本局是否为平局。
	ScoreDelta      int32            `bson:"score_delta"`         // 本局实际总分变动值。
	StreakBonus     int32            `bson:"streak_bonus"`        // 本局获得的连胜额外加分。
	CrossRealmBonus int32            `bson:"cross_realm_bonus"`   // 本局获得的同大境越阶加分。
	Rounds          int32            `bson:"rounds"`              // 本局战斗总行动数/回合数。
	FinishedUnix    int64            `bson:"finished_unix"`       // 本局结算时间戳（秒）。
	Allies          []MatchMemberDoc `bson:"allies,omitempty"`    // 除自身外的己方队友列表（1v1 为空）。
	Opponents       []MatchMemberDoc `bson:"opponents,omitempty"` // 敌方参战成员列表。
}

// PlayerDoc 持久化保存单个玩家在指定天梯模式下的当前赛季档案与近 20 场交锋录。
type PlayerDoc struct {
	ID               string           `bson:"_id"`                        // 文档主键，格式为 "{mode}_{uid}"。
	UID              uint64           `bson:"uid"`                        // 玩家唯一 UID。
	Mode             int32            `bson:"mode"`                       // 天梯对战模式（1/3/5）。
	SeasonID         int32            `bson:"season_id"`                  // 当前档案所属赛季编号。
	OriginServerID   uint32           `bson:"origin_server_id"`           // 玩家归属游戏服区服 ID。
	Name             string           `bson:"name"`                       // 玩家最近同步的昵称。
	AppearanceID     int32            `bson:"appearance_id"`              // 玩家最近同步的外观编号。
	RealmID          int32            `bson:"realm_id"`                   // 玩家当前修炼小境界编号。
	BracketID        int32            `bson:"bracket_id"`                 // 玩家当前所属大境界赛区编号。
	Score            int32            `bson:"score"`                      // 玩家当前赛季天梯积分。
	PeakScore        int32            `bson:"peak_score"`                 // 玩家本赛季达到的历史最高积分（用于段位首达校验）。
	Wins             int32            `bson:"wins"`                       // 本赛季累计胜场数。
	Losses           int32            `bson:"losses"`                     // 本赛季累计负场数。
	WinStreak        int32            `bson:"win_streak"`                 // 当前连续获胜场次。
	ProtectGamesLeft int32            `bson:"protect_games_left"`         // 当前剩余大段位掉段保护场次。
	ClaimedTierIDs   []int32          `bson:"claimed_tier_ids,omitempty"` // 本赛季已领取首达奖励的段位编号列表。
	History          []MatchRecordDoc `bson:"history,omitempty"`          // 最近 N 场交锋记录（最新在前）。
	UpdatedAt        int64            `bson:"updated_at"`                 // 最近一次积分或档案更新时间戳（毫秒）。

	Dirty    bool   `bson:"-"` // 内存脏标记，为真时需要异步落盘。
	revision uint64 `bson:"-"` // 内存递增版本号，用于存盘回执比对防覆盖。
}

// playerDocKey 拼装玩家在指定天梯模式下的唯一档案主键。
func playerDocKey(mode pb_ladder.LadderMode, uid uint64) string {
	return fmt.Sprintf("%d_%d", int32(mode), uid)
}

// MarkDirty 更新玩家档案修改时间戳、置脏并递增内存版本号。
func (p *PlayerDoc) MarkDirty(now time.Time) {
	if p == nil {
		return
	}
	p.UpdatedAt = now.UnixMilli()
	p.Dirty = true
	p.revision++
}

// WinRatePct 计算并返回玩家当前赛季的四舍五入胜率百分比（0~100）。
func (p *PlayerDoc) WinRatePct() int32 {
	total := p.Wins + p.Losses
	if total <= 0 {
		return 0
	}
	return int32((int64(p.Wins)*100 + int64(total)/2) / int64(total))
}

// HasClaimedTier 判断玩家本赛季是否已领取指定段位的首达奖励。
func (p *PlayerDoc) HasClaimedTier(tierID int32) bool {
	return slices.Contains(p.ClaimedTierIDs, tierID)
}

// Clone 深拷贝玩家档案与交锋录切片以生成安全的异步存盘快照。
func (p *PlayerDoc) Clone() *PlayerDoc {
	if p == nil {
		return nil
	}
	cp := *p
	if len(p.ClaimedTierIDs) > 0 {
		cp.ClaimedTierIDs = slices.Clone(p.ClaimedTierIDs)
	}
	if len(p.History) > 0 {
		cp.History = make([]MatchRecordDoc, len(p.History))
		for i, rec := range p.History {
			recCopy := rec
			if len(rec.Allies) > 0 {
				recCopy.Allies = slices.Clone(rec.Allies)
			}
			if len(rec.Opponents) > 0 {
				recCopy.Opponents = slices.Clone(rec.Opponents)
			}
			cp.History[i] = recCopy
		}
	}
	cp.Dirty = false
	return &cp
}

// ToProto 将单条持久化的交锋记录转换为对外下发的协议结构。
func (r MatchRecordDoc) ToProto() *pb_ladder.LadderMatchRecord {
	allies := make([]*pb_ladder.LadderMatchMember, 0, len(r.Allies))
	for _, m := range r.Allies {
		allies = append(allies, &pb_ladder.LadderMatchMember{
			Uid:          m.UID,
			Name:         m.Name,
			RealmId:      m.RealmID,
			AppearanceId: m.AppearanceID,
			Score:        m.Score,
			IsBot:        m.IsBot,
		})
	}
	opponents := make([]*pb_ladder.LadderMatchMember, 0, len(r.Opponents))
	for _, m := range r.Opponents {
		opponents = append(opponents, &pb_ladder.LadderMatchMember{
			Uid:          m.UID,
			Name:         m.Name,
			RealmId:      m.RealmID,
			AppearanceId: m.AppearanceID,
			Score:        m.Score,
			IsBot:        m.IsBot,
		})
	}
	return &pb_ladder.LadderMatchRecord{
		MatchId:         r.MatchID,
		Mode:            pb_ladder.LadderMode(r.Mode),
		Victory:         r.Victory,
		Draw:            r.Draw,
		ScoreDelta:      r.ScoreDelta,
		StreakBonus:     r.StreakBonus,
		CrossRealmBonus: r.CrossRealmBonus,
		Rounds:          r.Rounds,
		FinishedUnix:    r.FinishedUnix,
		Allies:          allies,
		Opponents:       opponents,
	}
}
