package internal

import (
	"fmt"
	"math"
	"sort"
	"time"

	"github.com/gogu-x/gogs/cross/kit"
	gameevent "github.com/gogu-x/gogs/game/event"
	"github.com/gogu-x/gogs/glconf"
	"github.com/gogu-x/gogs/pb/cspb/pb_battle"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
	"github.com/gogu-x/gogs/pb/cspb/pb_ladder"
	"github.com/gogu-x/gogs/pb/sspb"
	"github.com/gogu-x/tree"
	"github.com/gogu-x/tree/tlog"
	"github.com/google/uuid"
	"google.golang.org/protobuf/proto"
)

// initRouter 注册天梯赛管理 Actor 支持的全部跨服 RPC、定时撮合与生命周期事件路由。
func (m *Manager) initRouter() {
	tree.RegisterFunc(&m.router, (*sspb.Event)(nil), m.OnEvent)
	tree.RegisterFunc(&m.router, (*matchTickMsg)(nil), m.OnMatchTick)
	tree.RegisterFunc(&m.router, (*sspb.CrossGetLadderInfoReq)(nil), m.OnGetInfo)
	tree.RegisterFunc(&m.router, (*sspb.CrossGetLadderRankReq)(nil), m.OnGetRank)
	tree.RegisterFunc(&m.router, (*sspb.CrossGetLadderHistoryReq)(nil), m.OnGetHistory)
	tree.RegisterFunc(&m.router, (*sspb.CrossClaimLadderTierReq)(nil), m.OnClaimTier)
	tree.RegisterFunc(&m.router, (*sspb.CrossJoinLadderMatchReq)(nil), m.OnJoinMatch)
	tree.RegisterFunc(&m.router, (*sspb.CrossCancelLadderMatchReq)(nil), m.OnCancelMatch)
	tree.RegisterFunc(&m.router, (*sspb.CrossLadderBattleReadyReq)(nil), m.OnBattleReady)
	tree.RegisterFunc(&m.router, (*sspb.CrossSettleLadderMatchReq)(nil), m.OnSettleMatch)
	tree.RegisterFunc(&m.router, (*sspb.CrossSyncLadderRealmReq)(nil), m.OnSyncRealm)

	m.router.SetFallback(func(ctx tree.Context, msg interface{}) {
		ctx.Response(nil, fmt.Errorf("cross ladder: unsupported message %T", msg))
	})
}

// OnEvent 处理跨服进程开服就绪与停服摘流（清空匹配队列、触发存盘并等待存量对局结束）。
func (m *Manager) OnEvent(ctx tree.Context, msg *sspb.Event) {
	if gameevent.IsServerOpened(msg) {
		m.drain.MarkOpened()
		if tlog.Log != nil {
			tlog.Log.Info("[cross/ladder] 天梯赛跨服管理器已就绪, singleServerOnly=%v", m.opts.SingleServerOnly)
		}
		ctx.Response(nil, nil)
		return
	}
	if gameevent.IsServerClosing(msg) {
		m.cancelAllQueuedTickets(pb_ladder.LadderCancelReason_LADDER_CANCEL_REASON_SERVER_CLOSING)
		if m.lifecycle != nil {
			m.lifecycle.SaveAll(ctx, func(_ tree.Context, err error) {
				if err != nil && tlog.Log != nil {
					tlog.Log.Error("[cross/ladder] 停服前天梯存盘失败, err=%v", err)
				}
			})
		}
		if tlog.Log != nil {
			tlog.Log.Info("[cross/ladder] 天梯赛管理器进入停服摘流, activeMatches=%d", len(m.activeMatches))
		}
		m.drain.BeginDrain(ctx, len(m.activeMatches))
		return
	}
	ctx.Response(nil, fmt.Errorf("cross ladder: unsupported event %q", msg.GetName()))
}

// OnGetInfo 同步玩家最新境界与基础信息，返回当前赛季天梯面板个人摘要与活跃状态。
func (m *Manager) OnGetInfo(ctx tree.Context, req *sspb.CrossGetLadderInfoReq) {
	if req == nil || req.GetProfile() == nil {
		ctx.Response(&sspb.CrossGetLadderInfoAck{Code: pb_common.ErrCode_INVALID_LADDER_REQUEST}, nil)
		return
	}
	mode, _, ok := normalizeMode(req.GetMode())
	if !ok {
		ctx.Response(&sspb.CrossGetLadderInfoAck{Code: pb_common.ErrCode_INVALID_LADDER_REQUEST}, nil)
		return
	}
	ep, epOK := kit.EndpointFromProto(req.GetProfile().GetEndpoint())
	if !epOK {
		ctx.Response(&sspb.CrossGetLadderInfoAck{Code: pb_common.ErrCode_INVALID_LADDER_REQUEST}, nil)
		return
	}
	m.checkSeasonRollover(m.now())
	doc, migrated := m.ensurePlayerDoc(
		mode,
		ep.UID,
		uint32(ep.Source.ServerID),
		req.GetProfile().GetName(),
		req.GetProfile().GetAppearanceId(),
		req.GetProfile().GetRealmId(),
	)
	if migrated {
		m.removePlayerFromQueue(ep.UID, pb_ladder.LadderCancelReason_LADDER_CANCEL_REASON_BREAKTHROUGH, true)
	}
	ctx.Response(&sspb.CrossGetLadderInfoAck{
		Code:    pb_common.ErrCode_OK,
		Summary: m.buildPlayerSummary(doc),
	}, nil)
}

// OnGetRank 返回指定模式与大段位的前 N 名排行榜单及查询者本人排名条目（bracket_id=0 表示全段位总榜，>0 表示对应大段位榜，不区分境界）。
func (m *Manager) OnGetRank(ctx tree.Context, req *sspb.CrossGetLadderRankReq) {
	if req == nil {
		ctx.Response(&sspb.CrossGetLadderRankAck{Code: pb_common.ErrCode_INVALID_LADDER_REQUEST}, nil)
		return
	}
	mode, _, ok := normalizeMode(req.GetMode())
	if !ok {
		ctx.Response(&sspb.CrossGetLadderRankAck{Code: pb_common.ErrCode_INVALID_LADDER_REQUEST}, nil)
		return
	}
	m.checkSeasonRollover(m.now())
	rule := loadRuleSpec(mode)
	majorTier := req.GetBracketId()
	if majorTier < 0 {
		majorTier = 0
	}
	selfDoc := m.players[playerDocKey(mode, req.GetUid())]
	originServer := req.GetOriginServerId()
	if originServer == 0 && selfDoc != nil {
		originServer = selfDoc.OriginServerID
	}
	rt := m.getRankTable(mode, originServer, majorTier)
	entries := rt.topEntries(rule.RankTopLimit)

	var selfEntry *pb_ladder.LadderRankEntry
	if selfDoc != nil {
		selfRank := rt.rankOf(selfDoc.UID)
		if selfRank == 0 && majorTier > 0 {
			_, selfMajor := resolveMajorTier(selfDoc.Score)
			if selfMajor != majorTier {
				selfRank = m.getRankTable(mode, selfDoc.OriginServerID, selfMajor).rankOf(selfDoc.UID)
			}
		}
		selfEntry = &pb_ladder.LadderRankEntry{
			Rank:           selfRank,
			Uid:            selfDoc.UID,
			OriginServerId: selfDoc.OriginServerID,
			Name:           selfDoc.Name,
			RealmId:        selfDoc.RealmID,
			AppearanceId:   selfDoc.AppearanceID,
			Score:          selfDoc.Score,
			WinRatePct:     selfDoc.WinRatePct(),
		}
	}
	ctx.Response(&sspb.CrossGetLadderRankAck{
		Code:      pb_common.ErrCode_OK,
		Mode:      mode,
		BracketId: majorTier,
		Entries:   entries,
		SelfEntry: selfEntry,
	}, nil)
}

// OnGetHistory 返回指定玩家在当前赛季的近期交锋记录列表。
func (m *Manager) OnGetHistory(ctx tree.Context, req *sspb.CrossGetLadderHistoryReq) {
	if req == nil || req.GetUid() == 0 {
		ctx.Response(&sspb.CrossGetLadderHistoryAck{Code: pb_common.ErrCode_INVALID_LADDER_REQUEST}, nil)
		return
	}
	mode, _, ok := normalizeMode(req.GetMode())
	if !ok {
		ctx.Response(&sspb.CrossGetLadderHistoryAck{Code: pb_common.ErrCode_INVALID_LADDER_REQUEST}, nil)
		return
	}
	m.checkSeasonRollover(m.now())
	doc := m.players[playerDocKey(mode, req.GetUid())]
	var records []*pb_ladder.LadderMatchRecord
	if doc != nil {
		records = make([]*pb_ladder.LadderMatchRecord, 0, len(doc.History))
		for _, rec := range doc.History {
			records = append(records, rec.ToProto())
		}
	}
	ctx.Response(&sspb.CrossGetLadderHistoryAck{
		Code:    pb_common.ErrCode_OK,
		Mode:    mode,
		Records: records,
	}, nil)
}

// OnClaimTier 校验玩家本赛季历史峰值分是否达到目标段位并幂等标记已领，授权归属 Game 发放物品。
func (m *Manager) OnClaimTier(ctx tree.Context, req *sspb.CrossClaimLadderTierReq) {
	if req == nil || req.GetTierId() <= 0 {
		ctx.Response(&sspb.CrossClaimLadderTierAck{Code: pb_common.ErrCode_INVALID_LADDER_REQUEST}, nil)
		return
	}
	mode, _, ok := normalizeMode(req.GetMode())
	if !ok {
		ctx.Response(&sspb.CrossClaimLadderTierAck{Code: pb_common.ErrCode_INVALID_LADDER_REQUEST}, nil)
		return
	}
	ep, epOK := kit.EndpointFromProto(req.GetOperator())
	if !epOK {
		ctx.Response(&sspb.CrossClaimLadderTierAck{Code: pb_common.ErrCode_INVALID_LADDER_REQUEST}, nil)
		return
	}
	m.checkSeasonRollover(m.now())
	tier := glconf.GetLadderTierCfgNoErr(req.GetTierId())
	if tier == nil {
		ctx.Response(&sspb.CrossClaimLadderTierAck{Code: pb_common.ErrCode_CONFIG_UNAVAILABLE, Mode: mode, TierId: req.GetTierId()}, nil)
		return
	}
	doc := m.players[playerDocKey(mode, ep.UID)]
	rule := loadRuleSpec(mode)
	if doc == nil {
		ctx.Response(&sspb.CrossClaimLadderTierAck{Code: pb_common.ErrCode_LADDER_TIER_NOT_REACHED, Mode: mode, TierId: req.GetTierId()}, nil)
		return
	}
	// 默认无积分只有初始段位：未产生任何对局与积分前，不可提前领取初始段位首达奖励。
	reached := doc.PeakScore >= tier.MinScore && (tier.MinScore > rule.InitialScore || doc.Wins+doc.Losses > 0 || doc.PeakScore > rule.InitialScore)
	if !reached {
		ctx.Response(&sspb.CrossClaimLadderTierAck{
			Code:           pb_common.ErrCode_LADDER_TIER_NOT_REACHED,
			Mode:           mode,
			TierId:         req.GetTierId(),
			ClaimedTierIds: append([]int32(nil), doc.ClaimedTierIDs...),
		}, nil)
		return
	}
	if doc.HasClaimedTier(req.GetTierId()) {
		ctx.Response(&sspb.CrossClaimLadderTierAck{
			Code:           pb_common.ErrCode_LADDER_TIER_ALREADY_CLAIMED,
			Mode:           mode,
			TierId:         req.GetTierId(),
			ClaimedTierIds: append([]int32(nil), doc.ClaimedTierIDs...),
		}, nil)
		return
	}
	doc.ClaimedTierIDs = append(doc.ClaimedTierIDs, req.GetTierId())
	sort.Slice(doc.ClaimedTierIDs, func(i, j int) bool { return doc.ClaimedTierIDs[i] < doc.ClaimedTierIDs[j] })
	doc.MarkDirty(m.now())
	ctx.Response(&sspb.CrossClaimLadderTierAck{
		Code:           pb_common.ErrCode_OK,
		Mode:           mode,
		TierId:         req.GetTierId(),
		ClaimedTierIds: append([]int32(nil), doc.ClaimedTierIDs...),
	}, nil)
}

// OnJoinMatch 校验成员资格与单服约束，按当前段位将单排或预组队票据投入匹配池（不区分境界）并立即尝试一次撮合。
func (m *Manager) OnJoinMatch(ctx tree.Context, req *sspb.CrossJoinLadderMatchReq) {
	if !m.drain.CanAcceptNew() {
		ctx.Response(&sspb.CrossJoinLadderMatchAck{Code: pb_common.ErrCode_CROSS_UNAVAILABLE}, nil)
		return
	}
	if req == nil || len(req.GetMembers()) == 0 {
		ctx.Response(&sspb.CrossJoinLadderMatchAck{Code: pb_common.ErrCode_INVALID_LADDER_REQUEST}, nil)
		return
	}
	mode, teamSize, ok := normalizeMode(req.GetMode())
	if !ok || len(req.GetMembers()) > teamSize {
		ctx.Response(&sspb.CrossJoinLadderMatchAck{Code: pb_common.ErrCode_INVALID_LADDER_REQUEST, Mode: mode}, nil)
		return
	}
	now := m.now()
	m.checkSeasonRollover(now)
	rule := loadRuleSpec(mode)

	seenUID := make(map[uint64]bool, len(req.GetMembers()))
	candidates := make([]*LadderCandidate, 0, len(req.GetMembers()))
	var bracketID int32
	var originServer uint32
	var scoreSum, realmSum int64
	recentOpps := make(map[uint64]struct{})

	for _, prof := range req.GetMembers() {
		if prof == nil || prof.GetRole() == nil {
			ctx.Response(&sspb.CrossJoinLadderMatchAck{Code: pb_common.ErrCode_INVALID_LADDER_REQUEST, Mode: mode}, nil)
			return
		}
		ep, epOK := kit.EndpointFromProto(prof.GetEndpoint())
		if !epOK || seenUID[ep.UID] {
			ctx.Response(&sspb.CrossJoinLadderMatchAck{Code: pb_common.ErrCode_INVALID_LADDER_REQUEST, Mode: mode}, nil)
			return
		}
		seenUID[ep.UID] = true
		if prof.GetRealmId() < rule.UnlockRealmID {
			ctx.Response(&sspb.CrossJoinLadderMatchAck{Code: pb_common.ErrCode_LADDER_LOCKED, Mode: mode}, nil)
			return
		}
		if _, queued := m.playerTicket[ep.UID]; queued {
			ctx.Response(&sspb.CrossJoinLadderMatchAck{Code: pb_common.ErrCode_LADDER_ALREADY_MATCHING, Mode: mode}, nil)
			return
		}
		if _, fighting := m.playerActiveMatch[ep.UID]; fighting {
			ctx.Response(&sspb.CrossJoinLadderMatchAck{Code: pb_common.ErrCode_LADDER_IN_BATTLE, Mode: mode}, nil)
			return
		}
		if originServer == 0 {
			bracketID = resolveBracketID(prof.GetRealmId())
			originServer = uint32(ep.Source.ServerID)
		} else if m.opts.SingleServerOnly && uint32(ep.Source.ServerID) != originServer {
			ctx.Response(&sspb.CrossJoinLadderMatchAck{Code: pb_common.ErrCode_INVALID_LADDER_REQUEST, Mode: mode}, nil)
			return
		}

		doc, _ := m.ensurePlayerDoc(mode, ep.UID, uint32(ep.Source.ServerID), prof.GetName(), prof.GetAppearanceId(), prof.GetRealmId())
		_, docMajor := resolveMajorTier(doc.Score)
		rt := m.getRankTable(mode, doc.OriginServerID, docMajor)
		rank := rt.rankOf(doc.UID)
		candidates = append(candidates, &LadderCandidate{
			Endpoint:     ep,
			Name:         doc.Name,
			AppearanceID: doc.AppearanceID,
			RealmID:      doc.RealmID,
			BracketID:    doc.BracketID,
			Score:        doc.Score,
			Rank:         rank,
			WinRatePct:   doc.WinRatePct(),
			WinStreak:    doc.WinStreak,
			Role:         proto.Clone(prof.GetRole()).(*pb_battle.Role),
		})
		scoreSum += int64(doc.Score)
		realmSum += int64(doc.RealmID)
		for oppUID := range m.lastOpponents[ep.UID] {
			recentOpps[oppUID] = struct{}{}
		}
	}

	avgScore := int32(math.Round(float64(scoreSum) / float64(len(candidates))))
	tierID, majorTier := resolveMajorTier(avgScore)
	ticket := &MatchTicket{
		TicketID:       uuid.NewString(),
		Mode:           mode,
		TeamSize:       teamSize,
		BracketID:      bracketID,
		TierID:         tierID,
		MajorTier:      majorTier,
		OriginServerID: originServer,
		RoomID:         req.GetRoomId(),
		Members:        candidates,
		AvgScore:       avgScore,
		AvgRealmID:     int32(math.Round(float64(realmSum) / float64(len(candidates)))),
		EnqueuedAt:     now,
		LastOpponents:  recentOpps,
	}
	key := poolKey{Mode: mode}
	m.pools[key] = append(m.pools[key], ticket)
	for _, c := range candidates {
		m.playerTicket[c.Endpoint.UID] = ticket
	}

	ctx.Response(&sspb.CrossJoinLadderMatchAck{
		Code:              pb_common.ErrCode_OK,
		Mode:              mode,
		SearchStartedUnix: now.Unix(),
	}, nil)

	// 入队后立即尝试一轮撮合，降低双人同时入队时的等待延迟。
	m.runMatchPool(key, now)
}

// OnCancelMatch 将请求者所属的匹配票据移出排队池，并按原因决定是否推送取消通知。
func (m *Manager) OnCancelMatch(ctx tree.Context, req *sspb.CrossCancelLadderMatchReq) {
	if req == nil {
		ctx.Response(&sspb.CrossCancelLadderMatchAck{Code: pb_common.ErrCode_INVALID_LADDER_REQUEST}, nil)
		return
	}
	mode, _, ok := normalizeMode(req.GetMode())
	if !ok {
		ctx.Response(&sspb.CrossCancelLadderMatchAck{Code: pb_common.ErrCode_INVALID_LADDER_REQUEST}, nil)
		return
	}
	ep, epOK := kit.EndpointFromProto(req.GetOperator())
	if !epOK {
		ctx.Response(&sspb.CrossCancelLadderMatchAck{Code: pb_common.ErrCode_INVALID_LADDER_REQUEST, Mode: mode}, nil)
		return
	}
	reason := req.GetReason()
	if reason == pb_ladder.LadderCancelReason_LADDER_CANCEL_REASON_UNSPECIFIED {
		reason = pb_ladder.LadderCancelReason_LADDER_CANCEL_REASON_USER
	}
	// 仅在队列中才允许取消；若取消原因非用户主动（如异常/断线），也一并清理。
	notifyOthers := reason != pb_ladder.LadderCancelReason_LADDER_CANCEL_REASON_USER
	if !m.removePlayerFromQueue(ep.UID, reason, notifyOthers) {
		ctx.Response(&sspb.CrossCancelLadderMatchAck{Code: pb_common.ErrCode_LADDER_NOT_MATCHING, Mode: mode}, nil)
		return
	}
	ctx.Response(&sspb.CrossCancelLadderMatchAck{Code: pb_common.ErrCode_OK, Mode: mode}, nil)
}

// OnSyncRealm 在玩家本服突破境界后同步最新展示境界至跨服档案（按段位匹配打榜，不扣分、不迁区、不打断匹配）。
func (m *Manager) OnSyncRealm(ctx tree.Context, req *sspb.CrossSyncLadderRealmReq) {
	if req == nil || req.GetRealmId() <= 0 {
		ctx.Response(&sspb.CrossSyncLadderRealmAck{Code: pb_common.ErrCode_INVALID_LADDER_REQUEST}, nil)
		return
	}
	ep, epOK := kit.EndpointFromProto(req.GetOperator())
	if !epOK {
		ctx.Response(&sspb.CrossSyncLadderRealmAck{Code: pb_common.ErrCode_INVALID_LADDER_REQUEST}, nil)
		return
	}
	m.checkSeasonRollover(m.now())

	var latestMajorTier int32 = 1
	var latestScore int32
	modes := []pb_ladder.LadderMode{
		pb_ladder.LadderMode_LADDER_MODE_1V1,
		pb_ladder.LadderMode_LADDER_MODE_3V3,
		pb_ladder.LadderMode_LADDER_MODE_5V5,
	}
	for _, mode := range modes {
		key := playerDocKey(mode, ep.UID)
		if m.players[key] == nil && mode != pb_ladder.LadderMode_LADDER_MODE_1V1 {
			continue
		}
		doc, _ := m.ensurePlayerDoc(mode, ep.UID, uint32(ep.Source.ServerID), req.GetName(), req.GetAppearanceId(), req.GetRealmId())
		if mode == pb_ladder.LadderMode_LADDER_MODE_1V1 {
			_, latestMajorTier = resolveMajorTier(doc.Score)
			latestScore = doc.Score
		}
	}
	ctx.Response(&sspb.CrossSyncLadderRealmAck{
		Code:         pb_common.ErrCode_OK,
		Migrated:     false,
		NewBracketId: latestMajorTier,
		NewScore:     latestScore,
	}, nil)
}

// OnMatchTick 响应周期定时器：推进赛季切换、回收超时异常对局并对全部活跃匹配池执行一轮撮合。
func (m *Manager) OnMatchTick(_ tree.Context, _ *matchTickMsg) {
	defer m.scheduleMatchTick()
	if !m.drain.CanAcceptNew() {
		return
	}
	now := m.now()
	m.checkSeasonRollover(now)
	m.checkReadyTimeouts(now)
	m.expireStaleMatches(now)

	keys := make([]poolKey, 0, len(m.pools))
	for k := range m.pools {
		keys = append(keys, k)
	}
	for _, k := range keys {
		m.runMatchPool(k, now)
	}
}

// expireStaleMatches 清理超过最长存活保护期仍未收到结算的异常对局，避免玩家状态永久卡死。
func (m *Manager) expireStaleMatches(now time.Time) {
	for id, am := range m.activeMatches {
		if now.Sub(am.CreatedAt) > activeMatchTTL {
			if tlog.Log != nil {
				tlog.Log.Warn("[cross/ladder] 清理超时未结算天梯对局, matchID=%s battleID=%s", am.MatchID, am.BattleID)
			}
			m.cleanupActiveMatch(id)
		}
	}
}

// runMatchPool 对单个 (mode, bracketID) 匹配分桶执行真人优先撮合、超时补机器人与超时清理。
func (m *Manager) runMatchPool(key poolKey, now time.Time) {
	pool := m.pools[key]
	if len(pool) == 0 {
		return
	}
	_, teamSize, ok := normalizeMode(key.Mode)
	if !ok {
		return
	}
	rule := loadRuleSpec(key.Mode)
	matched, timedOut, remaining := TryMatchTickets(pool, teamSize, m.opts.SingleServerOnly, rule, now)
	// 真人优先匹配完成后，对等待达到 BotFillSec 秒的剩余票据从怪物表补充机器人成局。
	botMatched, remaining := TryBackfillWithBots(remaining, teamSize, m.opts.SingleServerOnly, rule, now)
	matched = append(matched, botMatched...)
	if len(remaining) == 0 {
		delete(m.pools, key)
	} else {
		m.pools[key] = remaining
	}

	for _, t := range timedOut {
		endpoints := make([]kit.Endpoint, 0, len(t.Members))
		for _, c := range t.Members {
			delete(m.playerTicket, c.Endpoint.UID)
			endpoints = append(endpoints, c.Endpoint)
		}
		_ = kit.Broadcast(m.notifier, endpoints, &pb_ladder.LadderMatchCancelledNtf{
			Mode:   t.Mode,
			Reason: pb_ladder.LadderCancelReason_LADDER_CANCEL_REASON_TIMEOUT,
		})
	}

	for _, pair := range matched {
		for _, c := range pair.Attackers {
			if !c.IsBot {
				delete(m.playerTicket, c.Endpoint.UID)
			}
		}
		for _, c := range pair.Defenders {
			if !c.IsBot {
				delete(m.playerTicket, c.Endpoint.UID)
			}
		}
		m.launchMatchedPair(pair, rule, now)
	}
}

// checkReadyTimeouts 检查等待全员加载超时的天梯对局：若已有部分真人就绪则兜底建战开打，若无人就绪则取消释放对局。
func (m *Manager) checkReadyTimeouts(now time.Time) {
	for id, am := range m.activeMatches {
		if am == nil || am.BattleID != "" || am.BattleCreating || am.ReadyDeadline.IsZero() {
			continue
		}
		if now.Before(am.ReadyDeadline) {
			continue
		}
		if len(am.ReadyUIDs) > 0 {
			if tlog.Log != nil {
				tlog.Log.Warn("[cross/ladder] 等待全员加载超时，按已就绪成员兜底创建战斗, matchID=%s ready=%d", id, len(am.ReadyUIDs))
			}
			m.createPVPBattleForMatch(am)
			continue
		}
		if tlog.Log != nil {
			tlog.Log.Warn("[cross/ladder] 等待全员加载超时且无真人上报就绪，取消对局, matchID=%s", id)
		}
		endpoints := collectHumanEndpoints(am)
		m.cleanupActiveMatch(id)
		_ = kit.Broadcast(m.notifier, endpoints, &pb_ladder.LadderMatchCancelledNtf{
			Mode:   am.Mode,
			Reason: pb_ladder.LadderCancelReason_LADDER_CANCEL_REASON_BATTLE_FAILED,
		})
	}
}

// collectHumanEndpoints 收集指定活跃对局中全部真人参战者的跨服回投端点列表。
func collectHumanEndpoints(am *activeMatch) []kit.Endpoint {
	if am == nil {
		return nil
	}
	endpoints := make([]kit.Endpoint, 0, len(am.Attackers)+len(am.Defenders))
	for _, c := range am.Attackers {
		if c != nil && !c.IsBot {
			endpoints = append(endpoints, c.Endpoint)
		}
	}
	for _, c := range am.Defenders {
		if c != nil && !c.IsBot {
			endpoints = append(endpoints, c.Endpoint)
		}
	}
	return endpoints
}

// OnBattleReady 接收客户端完成战斗加载页后的就绪通知；所有真人均通知就绪后才正式向 Battle 服务创建 PVP 战斗。
func (m *Manager) OnBattleReady(ctx tree.Context, req *sspb.CrossLadderBattleReadyReq) {
	if req == nil || req.GetMatchId() == "" {
		ctx.Response(&sspb.CrossLadderBattleReadyAck{Code: pb_common.ErrCode_INVALID_LADDER_REQUEST}, nil)
		return
	}
	ep, epOK := kit.EndpointFromProto(req.GetOperator())
	if !epOK {
		ctx.Response(&sspb.CrossLadderBattleReadyAck{Code: pb_common.ErrCode_INVALID_LADDER_REQUEST, MatchId: req.GetMatchId()}, nil)
		return
	}
	am := m.activeMatches[req.GetMatchId()]
	if am == nil || findCandidateTeam(am, ep.UID) == pb_battle.BattleTeam_BATTLE_TEAM_UNSPECIFIED {
		ctx.Response(&sspb.CrossLadderBattleReadyAck{Code: pb_common.ErrCode_INVALID_LADDER_REQUEST, MatchId: req.GetMatchId()}, nil)
		return
	}
	// 若战斗已经建好（如最后一人重复上报、兜底建战刚完成或重连补报），直接回传 battleID 供 Game 触发快照重同步。
	if am.BattleID != "" {
		ctx.Response(&sspb.CrossLadderBattleReadyAck{
			Code:     pb_common.ErrCode_OK,
			MatchId:  am.MatchID,
			BattleId: am.BattleID,
		}, nil)
		return
	}
	if am.ReadyUIDs == nil {
		am.ReadyUIDs = make(map[uint64]bool)
	}
	am.ReadyUIDs[ep.UID] = true
	if !am.BattleCreating && am.allHumansReady() {
		m.createPVPBattleForMatch(am)
	}
	ctx.Response(&sspb.CrossLadderBattleReadyAck{
		Code:    pb_common.ErrCode_OK,
		MatchId: am.MatchID,
	}, nil)
}

// launchMatchedPair 为撮合成功的双阵营名单登记活跃对局并先下发 VS 过场通知；
// 此时暂不创建战斗，等待全部真人客户端完成加载页并通知就绪后再统一创建 Battle 同步开战。
func (m *Manager) launchMatchedPair(pair MatchedPair, rule RuleSpec, now time.Time) {
	matchID := uuid.NewString()
	am := &activeMatch{
		MatchID:       matchID,
		Mode:          pair.Mode,
		BracketID:     pair.BracketID,
		Rule:          rule,
		Attackers:     pair.Attackers,
		Defenders:     pair.Defenders,
		ReadyUIDs:     make(map[uint64]bool),
		ReadyDeadline: now.Add(defaultReadyWaitTimeout),
		CreatedAt:     now,
		Phase:         pb_ladder.LadderPlayerPhase_LADDER_PLAYER_PHASE_MATCHED_VS,
	}
	m.activeMatches[matchID] = am
	for _, c := range am.Attackers {
		if !c.IsBot {
			m.playerActiveMatch[c.Endpoint.UID] = matchID
		}
	}
	for _, c := range am.Defenders {
		if !c.IsBot {
			m.playerActiveMatch[c.Endpoint.UID] = matchID
		}
	}

	// 向进攻方与防守方真人分别推送各自视角的匹配成功 VS 过场通知（此时尚未建战，battleID 为空）。
	atkFighters := candidatesToFighterProtos(am.Attackers, pb_battle.BattleTeam_BATTLE_TEAM_ATTACKER)
	defFighters := candidatesToFighterProtos(am.Defenders, pb_battle.BattleTeam_BATTLE_TEAM_DEFENDER)
	atkEndpoints := make([]kit.Endpoint, 0, len(am.Attackers))
	for _, c := range am.Attackers {
		if !c.IsBot {
			atkEndpoints = append(atkEndpoints, c.Endpoint)
		}
	}
	defEndpoints := make([]kit.Endpoint, 0, len(am.Defenders))
	for _, c := range am.Defenders {
		if !c.IsBot {
			defEndpoints = append(defEndpoints, c.Endpoint)
		}
	}
	_ = kit.Broadcast(m.notifier, atkEndpoints, &pb_ladder.LadderMatchedNtf{
		MatchId:        matchID,
		Mode:           am.Mode,
		VsCountdownSec: defaultVSCountdown,
		SelfTeam:       pb_battle.BattleTeam_BATTLE_TEAM_ATTACKER,
		Attackers:      atkFighters,
		Defenders:      defFighters,
	})
	_ = kit.Broadcast(m.notifier, defEndpoints, &pb_ladder.LadderMatchedNtf{
		MatchId:        matchID,
		Mode:           am.Mode,
		VsCountdownSec: defaultVSCountdown,
		SelfTeam:       pb_battle.BattleTeam_BATTLE_TEAM_DEFENDER,
		Attackers:      atkFighters,
		Defenders:      defFighters,
	})
}

// createPVPBattleForMatch 在所有真人加载完成后向 Battle 服务发起 NvN PVP（支持混排怪物表机器人）战斗创建。
func (m *Manager) createPVPBattleForMatch(am *activeMatch) {
	if am == nil || am.BattleCreating || am.BattleID != "" {
		return
	}
	am.BattleCreating = true
	matchID := am.MatchID
	members := make([]*pb_battle.InitialBattleMember, 0, len(am.Attackers)+len(am.Defenders))
	var firstHuman *pb_battle.InitialBattleMember
	appendSide := func(list []*LadderCandidate, team pb_battle.BattleTeam) {
		for _, c := range list {
			if c.IsBot {
				members = append(members, &pb_battle.InitialBattleMember{
					Team:            team,
					MonsterConfigId: c.MonsterConfigID,
				})
				continue
			}
			entry := &pb_battle.InitialBattleMember{
				Uid:      c.Endpoint.UID,
				Role:     proto.Clone(c.Role).(*pb_battle.Role),
				ServerId: uint32(c.Endpoint.Source.ServerID),
				NodeId:   uint32(c.Endpoint.Source.NodeID),
				Team:     team,
			}
			if firstHuman == nil {
				firstHuman = entry
			}
			members = append(members, entry)
		}
	}
	appendSide(am.Attackers, pb_battle.BattleTeam_BATTLE_TEAM_ATTACKER)
	appendSide(am.Defenders, pb_battle.BattleTeam_BATTLE_TEAM_DEFENDER)
	if firstHuman == nil {
		m.cleanupActiveMatch(matchID)
		return
	}
	startReq := &pb_battle.StartBattleReq{
		UID:            firstHuman.GetUid(),
		ServerID:       firstHuman.GetServerId(),
		SourceNodeId:   firstHuman.GetNodeId(),
		BattleType:     pb_battle.BattleType_BATTLE_TYPE_PVP,
		BusinessId:     matchID,
		ReconnectSec:   am.Rule.ReconnectSec,
		InitialMembers: members,
	}

	if err := m.launcher.CreatePVPBattle(m.self, startReq, func(_ tree.Context, battleID string, node BattleNode, err error) {
		m.onPVPBattleCreated(matchID, battleID, node, err)
	}); err != nil {
		m.onPVPBattleCreated(matchID, "", BattleNode{}, err)
	}
}

// onPVPBattleCreated 处理全员就绪后的 PVP 建战回执：成功时向真人所属 Game 下发预登记以放行开战快照，失败时回滚对局并取消提示。
func (m *Manager) onPVPBattleCreated(matchID, battleID string, node BattleNode, err error) {
	am := m.activeMatches[matchID]
	if am == nil {
		return
	}
	if err != nil || battleID == "" {
		if tlog.Log != nil {
			tlog.Log.Error("[cross/ladder] 创建 PVP 战斗失败, matchID=%s err=%v", matchID, err)
		}
		endpoints := collectHumanEndpoints(am)
		m.cleanupActiveMatch(matchID)
		_ = kit.Broadcast(m.notifier, endpoints, &pb_ladder.LadderMatchCancelledNtf{
			Mode:   am.Mode,
			Reason: pb_ladder.LadderCancelReason_LADDER_CANCEL_REASON_BATTLE_FAILED,
		})
		return
	}

	am.BattleID = battleID
	am.BattleNode = node
	am.Phase = pb_ladder.LadderPlayerPhase_LADDER_PLAYER_PHASE_IN_BATTLE

	// 通知所有真人参战玩家归属 Game 的 BATTLE_CLIENT 预登记本场 PVP 战斗路由与 matchID，
	// BattleActor 随之推送的 BattleCreatedNtf(CurrentMs=0) 将同步交付给正在加载页等待的双方客户端。
	notifySide := func(list []*LadderCandidate, team pb_battle.BattleTeam) {
		for _, c := range list {
			if c.IsBot {
				continue
			}
			_ = m.launcher.NotifyPrepared(c.Endpoint.Source, &sspb.CrossLadderBattlePreparedNtf{
				Uid:            c.Endpoint.UID,
				MatchId:        matchID,
				BattleId:       battleID,
				BattleServerId: uint32(node.ServerID),
				BattleNodeId:   uint32(node.NodeID),
				BattleType:     pb_battle.BattleType_BATTLE_TYPE_PVP,
				Team:           team,
				Mode:           am.Mode,
				Role:           proto.Clone(c.Role).(*pb_battle.Role),
			})
		}
	}
	notifySide(am.Attackers, pb_battle.BattleTeam_BATTLE_TEAM_ATTACKER)
	notifySide(am.Defenders, pb_battle.BattleTeam_BATTLE_TEAM_DEFENDER)
}

// OnSettleMatch 按 matchID 强幂等结算：首个到达的参战者回报触发双方一次性 ELO/榜单/交锋录结算并推送给全体参战者。
func (m *Manager) OnSettleMatch(ctx tree.Context, req *sspb.CrossSettleLadderMatchReq) {
	if req == nil || req.GetMatchId() == "" || req.GetBattleId() == "" {
		ctx.Response(&sspb.CrossSettleLadderMatchAck{Code: pb_common.ErrCode_INVALID_LADDER_REQUEST}, nil)
		return
	}
	ep, epOK := kit.EndpointFromProto(req.GetOperator())
	if !epOK {
		ctx.Response(&sspb.CrossSettleLadderMatchAck{Code: pb_common.ErrCode_INVALID_LADDER_REQUEST}, nil)
		return
	}
	matchID := req.GetMatchId()

	// 已结算幂等直返缓存结果，绝不双倍加减分。
	if receipt, done := m.settledReceipts[matchID]; done {
		detail := receipt.Results[ep.UID]
		var summary *pb_ladder.LadderPlayerSummary
		if detail != nil {
			if doc := m.players[playerDocKey(detail.GetMode(), ep.UID)]; doc != nil {
				summary = m.buildPlayerSummary(doc)
			}
		}
		ctx.Response(&sspb.CrossSettleLadderMatchAck{
			Code:       pb_common.ErrCode_OK,
			Settlement: detail,
			Summary:    summary,
		}, nil)
		return
	}

	am := m.activeMatches[matchID]
	if am == nil || (am.BattleID != "" && am.BattleID != req.GetBattleId()) {
		ctx.Response(&sspb.CrossSettleLadderMatchAck{Code: pb_common.ErrCode_INVALID_LADDER_REQUEST}, nil)
		return
	}
	if findCandidateTeam(am, ep.UID) == pb_battle.BattleTeam_BATTLE_TEAM_UNSPECIFIED {
		ctx.Response(&sspb.CrossSettleLadderMatchAck{Code: pb_common.ErrCode_INVALID_LADDER_REQUEST}, nil)
		return
	}

	now := m.now()
	rule := loadRuleSpec(am.Mode)
	rounds := int32(req.GetTotalActions())
	if rounds <= 0 {
		rounds = 1
	}

	buildDocs := func(list []*LadderCandidate) []*PlayerDoc {
		docs := make([]*PlayerDoc, 0, len(list))
		for _, c := range list {
			if c.IsBot {
				// 机器人构造临时虚拟档案参与阵营均分与交锋录，不入库不上榜。
				docs = append(docs, &PlayerDoc{
					UID:          0,
					Name:         c.Name,
					AppearanceID: c.AppearanceID,
					RealmID:      c.RealmID,
					BracketID:    c.BracketID,
					Score:        c.Score,
				})
				continue
			}
			doc, _ := m.ensurePlayerDoc(am.Mode, c.Endpoint.UID, uint32(c.Endpoint.Source.ServerID), c.Name, c.AppearanceID, c.RealmID)
			docs = append(docs, doc)
		}
		return docs
	}
	atkDocs := buildDocs(am.Attackers)
	defDocs := buildDocs(am.Defenders)

	outputs := ComputeMatchSettlement(matchID, req.GetBattleId(), am.Mode, atkDocs, defDocs, req.GetOutcome(), rounds, rule, now)

	// 记录近期交手的真人对手集合以降低下一局立即撞车概率。
	recordLastOpps := func(side, opps []*LadderCandidate) {
		for _, c := range side {
			if c.IsBot {
				continue
			}
			set := make(map[uint64]struct{}, len(opps))
			for _, o := range opps {
				if !o.IsBot {
					set[o.Endpoint.UID] = struct{}{}
				}
			}
			m.lastOpponents[c.Endpoint.UID] = set
		}
	}
	recordLastOpps(am.Attackers, am.Defenders)
	recordLastOpps(am.Defenders, am.Attackers)

	// 失效受影响的段位榜与总榜缓存，并按最新段位回填名次。
	allCandidates := append(append([]*LadderCandidate(nil), am.Attackers...), am.Defenders...)
	for _, c := range allCandidates {
		if c.IsBot {
			continue
		}
		if doc := m.players[playerDocKey(am.Mode, c.Endpoint.UID)]; doc != nil {
			m.invalidateRankings(am.Mode, doc.OriginServerID)
		}
	}
	m.cleanupActiveMatch(matchID)

	receipt := &settledReceipt{
		MatchID:   matchID,
		BattleID:  req.GetBattleId(),
		SettledAt: now,
		Results:   make(map[uint64]*pb_ladder.LadderSettlementDetail, len(outputs)),
	}
	for _, c := range allCandidates {
		if c.IsBot {
			continue
		}
		out := outputs[c.Endpoint.UID]
		doc := m.players[playerDocKey(am.Mode, c.Endpoint.UID)]
		if out == nil || doc == nil {
			continue
		}
		_, docMajor := resolveMajorTier(doc.Score)
		rt := m.getRankTable(am.Mode, doc.OriginServerID, docMajor)
		out.Detail.BracketRank = rt.rankOf(doc.UID)
		receipt.Results[doc.UID] = out.Detail
		summary := m.buildPlayerSummary(doc)
		// 向每位参战真人玩家推送个人专属结算明细与最新天梯档案。
		_ = kit.Broadcast(m.notifier, []kit.Endpoint{c.Endpoint}, &pb_ladder.LadderSettledNtf{
			Settlement: out.Detail,
			Summary:    summary,
		})
	}
	if len(m.settledReceipts) >= maxSettledCacheSize {
		m.pruneSettledReceipts()
	}
	m.settledReceipts[matchID] = receipt

	var callerSummary *pb_ladder.LadderPlayerSummary
	if doc := m.players[playerDocKey(am.Mode, ep.UID)]; doc != nil {
		callerSummary = m.buildPlayerSummary(doc)
	}
	ctx.Response(&sspb.CrossSettleLadderMatchAck{
		Code:       pb_common.ErrCode_OK,
		Settlement: receipt.Results[ep.UID],
		Summary:    callerSummary,
	}, nil)
}

// pruneSettledReceipts 按结算时间淘汰最早的一半幂等缓存，控制内存占用上限。
func (m *Manager) pruneSettledReceipts() {
	type entry struct {
		id string // 对局编号。
		at int64  // 结算纳秒时间戳。
	}
	items := make([]entry, 0, len(m.settledReceipts))
	for id, r := range m.settledReceipts {
		items = append(items, entry{id: id, at: r.SettledAt.UnixNano()})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].at < items[j].at })
	half := len(items) / 2
	for i := 0; i < half; i++ {
		delete(m.settledReceipts, items[i].id)
	}
}
