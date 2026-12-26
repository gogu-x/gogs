package internal

import (
	"fmt"
	"math"
	"time"

	"github.com/gogu-x/gogs/cross/kit"
	"github.com/gogu-x/gogs/def"
	"github.com/gogu-x/gogs/pb/cspb/pb_battle"
	"github.com/gogu-x/gogs/pb/cspb/pb_ladder"
	"github.com/gogu-x/tree"
	"github.com/gogu-x/tree/db/mongorpc"
	"github.com/gogu-x/tree/timer"
	"github.com/gogu-x/tree/tlog"
	"go.mongodb.org/mongo-driver/v2/bson"
)

const (
	// ladderMailboxSize 是天梯赛管理 Actor 的邮箱容量。
	ladderMailboxSize = 8192
	// ladderTimerChanLen 是天梯时间轮回调通道长度。
	ladderTimerChanLen = 32
	// matchTickTimerType 是周期撮合与赛季检查定时器类型。
	matchTickTimerType = timer.TimerType(3000)
	// defaultMatchInterval 是匹配扫描的默认时间间隔。
	defaultMatchInterval = time.Second
	// defaultVSCountdown 是匹配成功 VS 过场默认倒计时秒数。
	defaultVSCountdown = 3
	// defaultReadyWaitTimeout 是等待双方客户端加载完成上报的最长兜底时长（含 3s VS 过场与加载时间）。
	defaultReadyWaitTimeout = 15 * time.Second
	// maxSettledCacheSize 是内存中保留的已结算幂等凭证最大条数。
	maxSettledCacheSize = 2048
	// activeMatchTTL 是进行中对局未收到结算时的最长存活保护时间。
	activeMatchTTL = 10 * time.Minute
)

// Options 定义跨服天梯赛管理 Actor 的启动依赖与策略开关。
type Options struct {
	ServerID           int              // 本 Cross 节点所属区服 ID。
	NodeID             int              // 本 Cross 节点编号。
	SingleServerOnly   bool             // 是否仅限同区服内匹配与打榜（false 表示全跨服共享）。
	Notifier           kit.Notifier     // 向归属 Game 节点批量推送客户端通知的实现。
	BattleLauncher     BattleLauncher   // 发起 PVP 战斗及下发预登记通知的传输器。
	MatchTickInterval  time.Duration    // 匹配队列扫描定时周期（默认 1 秒）。
	Now                func() time.Time // 获取当前时间的函数（便于单测注入可控时钟）。
	DisablePersistence bool             // 是否禁用 MongoDB 持久化（用于纯内存单元测试）。
}

// poolKey 标识一个独立的匹配队列分桶（按对战模式隔离，池内按当前段位逐步扩圈撮合，不区分境界）。
type poolKey struct {
	Mode pb_ladder.LadderMode // 对战模式（1v1 / 3v3 / 5v5）。
}

// activeMatch 记录一场已撮合成功、等待全员加载完成或正在进行中的天梯对局上下文。
type activeMatch struct {
	MatchID        string                      // 全局唯一天梯对局编号。
	BattleID       string                      // 关联的 Battle 服务战斗编号（全员加载完成后创建填充）。
	BattleNode     BattleNode                  // 承载本场战斗的 Battle 节点地址。
	Mode           pb_ladder.LadderMode        // 对战模式。
	BracketID      int32                       // 所属大境界赛区编号。
	Rule           RuleSpec                    // 本场开局使用的天梯规则快照。
	Attackers      []*LadderCandidate          // 进攻方参战成员列表。
	Defenders      []*LadderCandidate          // 防守方参战成员列表。
	ReadyUIDs      map[uint64]bool             // 已完成客户端加载并上报就绪的真人玩家 UID 集合。
	BattleCreating bool                        // 是否已向 Battle 服务发起建战请求（防重复创建）。
	ReadyDeadline  time.Time                   // 等待全员加载就绪的兜底截止时间。
	CreatedAt      time.Time                   // 撮合创建时间戳。
	Phase          pb_ladder.LadderPlayerPhase // 当前对局所处阶段（VS/加载等待 或 战斗中）。
}

// allHumansReady 判断本场对局中的所有真人参战者是否均已上报客户端加载完成（机器人默认就绪）。
func (am *activeMatch) allHumansReady() bool {
	if am == nil {
		return false
	}
	humans := 0
	for _, c := range am.Attackers {
		if c == nil || c.IsBot {
			continue
		}
		humans++
		if !am.ReadyUIDs[c.Endpoint.UID] {
			return false
		}
	}
	for _, c := range am.Defenders {
		if c == nil || c.IsBot {
			continue
		}
		humans++
		if !am.ReadyUIDs[c.Endpoint.UID] {
			return false
		}
	}
	return humans > 0
}

// settledReceipt 缓存已完成结算的对局结果，用于双方回报时的强幂等去重。
type settledReceipt struct {
	MatchID   string                                       // 已结算的对局编号。
	BattleID  string                                       // 已结算的战斗编号。
	SettledAt time.Time                                    // 结算完成时间。
	Results   map[uint64]*pb_ladder.LadderSettlementDetail // 各参战玩家 UID 对应的个人结算明细。
}

// matchTickMsg 是驱动匹配池周期扫描与赛季检查的内部邮箱消息。
type matchTickMsg struct{}

// Manager 是 Cross 进程顶层的天梯赛管理 Actor，统一承载赛季、匹配池、排行榜、积分结算与交锋录。
type Manager struct {
	router            tree.Router                    // 邮箱消息类型路由器。
	self              tree.PID                       // 当前 Actor 的自身进程地址。
	opts              Options                        // 启动配置与策略开关。
	notifier          kit.Notifier                   // 跨服批量通知推送器。
	launcher          BattleLauncher                 // PVP 战斗创建与预登记调用器。
	nowFunc           func() time.Time               // 当前时间获取函数。
	drain             kit.DrainTracker               // 开服就绪与停服摘流状态机。
	wheel             *timer.TimeWheel               // 定时撮合与存盘时间轮。
	lifecycle         *mongorpc.Lifecycle            // MongoDB 加载与周期存盘生命周期管理器。
	season            *SeasonDoc                     // 当前生效的赛季文档。
	players           map[string]*PlayerDoc          // 玩家天梯档案索引（key = "{mode}_{uid}"）。
	rankings          map[rankBucketKey]*rankTable   // 惰性重建的各赛区排行榜缓存。
	pools             map[poolKey][]*MatchTicket     // 按 (mode, bracketID) 分桶的匹配票据队列。
	playerTicket      map[uint64]*MatchTicket        // 玩家 UID 到当前所在匹配票据的索引（防止重复入队）。
	activeMatches     map[string]*activeMatch        // 进行中的天梯对局表（matchID -> activeMatch）。
	playerActiveMatch map[uint64]string              // 玩家 UID 到当前进行中对局编号的索引。
	settledReceipts   map[string]*settledReceipt     // 已结算对局的幂等凭证缓存。
	lastOpponents     map[uint64]map[uint64]struct{} // 玩家最近交手的对手 UID 集合（降低连续撞车）。
}

// NewManager 创建天梯赛玩法管理 Actor。
func NewManager(opts Options) *Manager {
	if opts.Notifier == nil {
		opts.Notifier = kit.NewNATSNotifier()
	}
	if opts.BattleLauncher == nil {
		opts.BattleLauncher = &NATSBattleLauncher{}
	}
	if opts.MatchTickInterval <= 0 {
		opts.MatchTickInterval = defaultMatchInterval
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	return &Manager{
		opts:              opts,
		notifier:          opts.Notifier,
		launcher:          opts.BattleLauncher,
		nowFunc:           opts.Now,
		players:           make(map[string]*PlayerDoc),
		rankings:          make(map[rankBucketKey]*rankTable),
		pools:             make(map[poolKey][]*MatchTicket),
		playerTicket:      make(map[uint64]*MatchTicket),
		activeMatches:     make(map[string]*activeMatch),
		playerActiveMatch: make(map[uint64]string),
		settledReceipts:   make(map[string]*settledReceipt),
		lastOpponents:     make(map[uint64]map[uint64]struct{}),
	}
}

// Name 返回天梯赛管理 Actor 的跨进程寻址注册名。
func (m *Manager) Name() string { return def.CrossLadder }

// MailboxSize 返回天梯赛管理 Actor 的邮箱容量。
func (m *Manager) MailboxSize() int { return ladderMailboxSize }

// OnInit 初始化消息路由、默认赛季、匹配定时轮与可选的 MongoDB 持久化加载。
func (m *Manager) OnInit(ctx tree.Context) {
	m.self = ctx.Self()
	m.initRouter()
	m.ensureSeasonInitialized(m.now())

	m.wheel = timer.NewTimeWheel(ladderTimerChanLen, m.self)
	m.wheel.Register(matchTickTimerType, func(interface{}) {
		_ = tree.TrySend(m.self, &matchTickMsg{})
	})
	m.scheduleMatchTick()

	if !m.opts.DisablePersistence {
		if _, hasMongo := ctx.Lookup(def.Mongo); hasMongo {
			m.initPersistence(ctx)
		}
	}
}

// OnStop 停止天梯赛管理 Actor 持有的时间轮资源。
func (m *Manager) OnStop(_ tree.Context) {
	if m.wheel != nil {
		m.wheel.Stop()
		m.wheel = nil
	}
}

// HandleMessage 将收到的邮箱消息委托给已注册的类型路由处理。
func (m *Manager) HandleMessage(ctx tree.Context, msg interface{}) {
	m.router.Route(ctx, msg)
}

// now 返回当前逻辑时间。
func (m *Manager) now() time.Time {
	return m.nowFunc()
}

// scheduleMatchTick 安排下一次匹配池扫描定时唤醒。
func (m *Manager) scheduleMatchTick() {
	if m.wheel == nil {
		return
	}
	m.wheel.After(matchTickTimerType, m.opts.MatchTickInterval, nil)
}

// initPersistence 注册赛季与玩家天梯档案存盘模型，并从 cross 库全量恢复当前数据。
func (m *Manager) initPersistence(ctx tree.Context) {
	store := mongorpc.NewStore(def.Mongo)
	m.lifecycle = mongorpc.NewLifecycle(store, m.wheel, ctx)
	if err := m.lifecycle.Register(&seasonPersistenceModel{mgr: m}); err != nil {
		tlog.Log.Error("[cross/ladder] 注册赛季持久化模型失败, err=%v", err)
		return
	}
	if err := m.lifecycle.Register(&playerPersistenceModel{mgr: m}); err != nil {
		tlog.Log.Error("[cross/ladder] 注册玩家持久化模型失败, err=%v", err)
		return
	}
	m.lifecycle.LoadAll(ctx, (*SeasonDoc)(nil), bson.M{}, func(_ tree.Context, value interface{}, err error) {
		if err != nil {
			tlog.Log.Error("[cross/ladder] 加载赛季文档失败, err=%v", err)
			return
		}
		if loaded, ok := value.(*[]SeasonDoc); ok && loaded != nil {
			for i := range *loaded {
				doc := &(*loaded)[i]
				if doc.ID == currentSeasonDocID {
					m.season = doc
					break
				}
			}
		}
		m.ensureSeasonInitialized(m.now())
	})
	m.lifecycle.LoadAll(ctx, (*PlayerDoc)(nil), bson.M{}, func(_ tree.Context, value interface{}, err error) {
		if err != nil {
			tlog.Log.Error("[cross/ladder] 加载天梯玩家档案失败, err=%v", err)
			return
		}
		if loaded, ok := value.(*[]PlayerDoc); ok && loaded != nil {
			for i := range *loaded {
				doc := &(*loaded)[i]
				if doc.UID == 0 {
					continue
				}
				if doc.ID == "" {
					doc.ID = playerDocKey(pb_ladder.LadderMode(doc.Mode), doc.UID)
				}
				m.players[doc.ID] = doc
			}
		}
		m.rankings = make(map[rankBucketKey]*rankTable)
		if tlog.Log != nil {
			tlog.Log.Info("[cross/ladder] 已加载天梯玩家档案, count=%d", len(m.players))
		}
	})
}

// ensureSeasonInitialized 确保当前内存存在有效的赛季文档，首次启动时按配置创建 S1 赛季。
func (m *Manager) ensureSeasonInitialized(now time.Time) {
	if m.season != nil && m.season.SeasonID > 0 && m.season.EndUnix > 0 {
		return
	}
	rule := loadRuleSpec(pb_ladder.LadderMode_LADDER_MODE_1V1)
	days := int64(rule.SeasonDays)
	if days <= 0 {
		days = 28
	}
	start := now.Unix()
	m.season = &SeasonDoc{
		ID:         currentSeasonDocID,
		SeasonID:   1,
		SeasonName: rule.SeasonName,
		StartUnix:  start,
		EndUnix:    start + days*86400,
	}
	m.season.MarkDirty()
}

// checkSeasonRollover 检查赛季是否到期；到期时推进新赛季并执行软重置（赛季排名奖励暂留配置待邮件系统接入）。
func (m *Manager) checkSeasonRollover(now time.Time) {
	m.ensureSeasonInitialized(now)
	if now.Unix() < m.season.EndUnix {
		return
	}
	rule := loadRuleSpec(pb_ladder.LadderMode_LADDER_MODE_1V1)
	m.cancelAllQueuedTickets(pb_ladder.LadderCancelReason_LADDER_CANCEL_REASON_SEASON_END)

	m.season.SeasonID++
	m.season.SeasonName = rule.SeasonName
	m.season.StartUnix = now.Unix()
	m.season.EndUnix = now.Unix() + int64(rule.SeasonDays)*86400
	m.season.MarkDirty()

	for _, doc := range m.players {
		if doc == nil {
			continue
		}
		m.softResetPlayerForSeason(doc, rule, now)
	}
	m.rankings = make(map[rankBucketKey]*rankTable)
	if tlog.Log != nil {
		tlog.Log.Info("[cross/ladder] 天梯赛季切换完成, newSeasonID=%d players=%d", m.season.SeasonID, len(m.players))
	}
}

// softResetPlayerForSeason 对单个玩家档案执行新赛季软重置（保留超出初始分部分的指定百分比并清空战绩与首达标记）。
func (m *Manager) softResetPlayerForSeason(doc *PlayerDoc, rule RuleSpec, now time.Time) {
	if doc.SeasonID == m.season.SeasonID {
		return
	}
	extra := doc.Score - rule.InitialScore
	if extra < 0 {
		extra = 0
	}
	kept := int32(math.Round(float64(extra) * float64(rule.SeasonResetKeepPct) / 100.0))
	newScore := rule.InitialScore + kept
	doc.SeasonID = m.season.SeasonID
	doc.Score = newScore
	doc.PeakScore = newScore
	doc.Wins = 0
	doc.Losses = 0
	doc.WinStreak = 0
	doc.ProtectGamesLeft = 0
	doc.ClaimedTierIDs = nil
	doc.History = nil
	doc.MarkDirty(now)
}

// serverScope 根据单服/跨服开关返回排行榜分桶使用的区服作用域（0 表示跨服共享）。
func (m *Manager) serverScope(originServerID uint32) uint32 {
	if m.opts.SingleServerOnly {
		return originServerID
	}
	return 0
}

// invalidateRankings 清除指定模式与区服作用域下的全部段位榜及总榜缓存，供下次查询时按最新积分重建。
func (m *Manager) invalidateRankings(mode pb_ladder.LadderMode, originServerID uint32) {
	scope := m.serverScope(originServerID)
	for k := range m.rankings {
		if k.Mode == mode && k.ServerScope == scope {
			delete(m.rankings, k)
		}
	}
}

// getRankTable 获取或按需重建指定模式与大段位的排行榜视图（majorTier=0 为全段位总榜，>0 为对应大段位榜，不区分境界，仅收录已参战或有积分的真人玩家）。
func (m *Manager) getRankTable(mode pb_ladder.LadderMode, originServerID uint32, majorTier int32) *rankTable {
	if majorTier < 0 {
		majorTier = 0
	}
	key := rankBucketKey{
		Mode:        mode,
		ServerScope: m.serverScope(originServerID),
		MajorTier:   majorTier,
	}
	if rt, ok := m.rankings[key]; ok {
		return rt
	}
	rule := loadRuleSpec(mode)
	docs := make([]*PlayerDoc, 0)
	for _, doc := range m.players {
		if doc == nil || pb_ladder.LadderMode(doc.Mode) != mode {
			continue
		}
		if doc.Wins+doc.Losses == 0 && doc.Score <= rule.InitialScore {
			continue
		}
		if m.opts.SingleServerOnly && doc.OriginServerID != originServerID {
			continue
		}
		if majorTier > 0 {
			_, docMajor := resolveMajorTier(doc.Score)
			if docMajor != majorTier {
				continue
			}
		}
		docs = append(docs, doc)
	}
	rt := rebuildRankTable(docs)
	m.rankings[key] = rt
	return rt
}

// ensurePlayerDoc 获取或创建玩家在指定模式下的天梯档案，并同步最新昵称、外观与展示境界（按段位匹配打榜，不因境界突破扣分或迁区）。
func (m *Manager) ensurePlayerDoc(
	mode pb_ladder.LadderMode,
	uid uint64,
	originServerID uint32,
	name string,
	appearanceID int32,
	realmID int32,
) (*PlayerDoc, bool) {
	now := m.now()
	m.ensureSeasonInitialized(now)
	rule := loadRuleSpec(mode)
	if realmID <= 0 {
		realmID = rule.UnlockRealmID
	}
	bracketID := resolveBracketID(realmID)
	key := playerDocKey(mode, uid)
	doc := m.players[key]
	if doc == nil {
		doc = &PlayerDoc{
			ID:             key,
			UID:            uid,
			Mode:           int32(mode),
			SeasonID:       m.season.SeasonID,
			OriginServerID: originServerID,
			Name:           name,
			AppearanceID:   appearanceID,
			RealmID:        realmID,
			BracketID:      bracketID,
			Score:          rule.InitialScore,
			PeakScore:      rule.InitialScore,
		}
		doc.MarkDirty(now)
		m.players[key] = doc
		m.invalidateRankings(mode, originServerID)
		return doc, false
	}

	if doc.SeasonID != m.season.SeasonID {
		m.softResetPlayerForSeason(doc, rule, now)
		m.invalidateRankings(mode, doc.OriginServerID)
	}

	changed := false
	if originServerID > 0 && doc.OriginServerID != originServerID {
		oldScope := doc.OriginServerID
		doc.OriginServerID = originServerID
		m.invalidateRankings(mode, oldScope)
		m.invalidateRankings(mode, originServerID)
		changed = true
	}
	if name != "" && doc.Name != name {
		doc.Name = name
		changed = true
	}
	if appearanceID > 0 && doc.AppearanceID != appearanceID {
		doc.AppearanceID = appearanceID
		changed = true
	}
	if realmID > 0 && doc.RealmID != realmID {
		doc.RealmID = realmID
		doc.BracketID = bracketID
		changed = true
	}
	if changed {
		doc.MarkDirty(now)
	}
	return doc, false
}

// buildPlayerSummary 组装下发给客户端的天梯主界面个人档案与当前匹配/对局恢复信息。
func (m *Manager) buildPlayerSummary(doc *PlayerDoc) *pb_ladder.LadderPlayerSummary {
	if doc == nil {
		return nil
	}
	mode := pb_ladder.LadderMode(doc.Mode)
	rule := loadRuleSpec(mode)
	tierID, majorTier := resolveMajorTier(doc.Score)
	rt := m.getRankTable(mode, doc.OriginServerID, majorTier)
	rank := rt.rankOf(doc.UID)
	hasScore := doc.Wins+doc.Losses > 0 || doc.Score > rule.InitialScore
	summary := &pb_ladder.LadderPlayerSummary{
		SeasonId:         m.season.SeasonID,
		SeasonName:       m.season.SeasonName,
		SeasonEndUnix:    m.season.EndUnix,
		Mode:             mode,
		BracketId:        majorTier,
		RealmId:          doc.RealmID,
		Score:            doc.Score,
		PeakScore:        doc.PeakScore,
		Wins:             doc.Wins,
		Losses:           doc.Losses,
		WinStreak:        doc.WinStreak,
		BracketRank:      rank,
		ProtectGamesLeft: doc.ProtectGamesLeft,
		ClaimedTierIds:   append([]int32(nil), doc.ClaimedTierIDs...),
		Phase:            pb_ladder.LadderPlayerPhase_LADDER_PLAYER_PHASE_IDLE,
		TierId:           tierID,
		HasScore:         hasScore,
	}
	if ticket := m.playerTicket[doc.UID]; ticket != nil && ticket.Mode == mode {
		summary.Phase = pb_ladder.LadderPlayerPhase_LADDER_PLAYER_PHASE_SEARCHING
		summary.SearchStartedUnix = ticket.EnqueuedAt.Unix()
	} else if matchID, ok := m.playerActiveMatch[doc.UID]; ok {
		if am := m.activeMatches[matchID]; am != nil && am.Mode == mode {
			summary.Phase = am.Phase
			summary.ActiveMatchId = am.MatchID
			summary.ActiveBattleId = am.BattleID
			summary.ActiveAttackers = candidatesToFighterProtos(am.Attackers, pb_battle.BattleTeam_BATTLE_TEAM_ATTACKER)
			summary.ActiveDefenders = candidatesToFighterProtos(am.Defenders, pb_battle.BattleTeam_BATTLE_TEAM_DEFENDER)
			summary.SelfTeam = findCandidateTeam(am, doc.UID)
		}
	}
	return summary
}

// candidatesToFighterProtos 将单阵营候选人列表转换为 VS 过场与状态恢复协议列表。
func candidatesToFighterProtos(list []*LadderCandidate, team pb_battle.BattleTeam) []*pb_ladder.LadderFighterInfo {
	out := make([]*pb_ladder.LadderFighterInfo, 0, len(list))
	for _, c := range list {
		if c == nil {
			continue
		}
		out = append(out, &pb_ladder.LadderFighterInfo{
			Uid:             c.Endpoint.UID,
			OriginServerId:  uint32(c.Endpoint.Source.ServerID),
			Name:            c.Name,
			RealmId:         c.RealmID,
			AppearanceId:    c.AppearanceID,
			Score:           c.Score,
			Rank:            c.Rank,
			WinRatePct:      c.WinRatePct,
			WinStreak:       c.WinStreak,
			Team:            team,
			IsBot:           c.IsBot,
			MonsterConfigId: c.MonsterConfigID,
		})
	}
	return out
}

// findCandidateTeam 查找指定玩家在当前进行中对局里的所属阵营，未参战返回未指定。
func findCandidateTeam(am *activeMatch, uid uint64) pb_battle.BattleTeam {
	if am == nil {
		return pb_battle.BattleTeam_BATTLE_TEAM_UNSPECIFIED
	}
	for _, c := range am.Attackers {
		if c.Endpoint.UID == uid {
			return pb_battle.BattleTeam_BATTLE_TEAM_ATTACKER
		}
	}
	for _, c := range am.Defenders {
		if c.Endpoint.UID == uid {
			return pb_battle.BattleTeam_BATTLE_TEAM_DEFENDER
		}
	}
	return pb_battle.BattleTeam_BATTLE_TEAM_UNSPECIFIED
}

// removePlayerFromQueue 将指定玩家所在的匹配票据移出队列，并按需向票据内全员推送取消通知。
func (m *Manager) removePlayerFromQueue(uid uint64, reason pb_ladder.LadderCancelReason, notify bool) bool {
	ticket := m.playerTicket[uid]
	if ticket == nil {
		return false
	}
	key := poolKey{Mode: ticket.Mode}
	pool := m.pools[key]
	nextPool := pool[:0]
	for _, t := range pool {
		if t.TicketID != ticket.TicketID {
			nextPool = append(nextPool, t)
		}
	}
	if len(nextPool) == 0 {
		delete(m.pools, key)
	} else {
		m.pools[key] = nextPool
	}
	endpoints := make([]kit.Endpoint, 0, len(ticket.Members))
	for _, member := range ticket.Members {
		delete(m.playerTicket, member.Endpoint.UID)
		endpoints = append(endpoints, member.Endpoint)
	}
	if notify && len(endpoints) > 0 {
		_ = kit.Broadcast(m.notifier, endpoints, &pb_ladder.LadderMatchCancelledNtf{
			Mode:   ticket.Mode,
			Reason: reason,
		})
	}
	return true
}

// cancelAllQueuedTickets 清空当前全部匹配池中的排队票据并向所有排队玩家广播取消原因。
func (m *Manager) cancelAllQueuedTickets(reason pb_ladder.LadderCancelReason) {
	seen := make(map[string]bool)
	for _, ticket := range m.playerTicket {
		if ticket == nil || seen[ticket.TicketID] {
			continue
		}
		seen[ticket.TicketID] = true
		endpoints := make([]kit.Endpoint, 0, len(ticket.Members))
		for _, member := range ticket.Members {
			endpoints = append(endpoints, member.Endpoint)
		}
		_ = kit.Broadcast(m.notifier, endpoints, &pb_ladder.LadderMatchCancelledNtf{
			Mode:   ticket.Mode,
			Reason: reason,
		})
	}
	m.pools = make(map[poolKey][]*MatchTicket)
	m.playerTicket = make(map[uint64]*MatchTicket)
}

// cleanupActiveMatch 释放指定进行中对局的索引并通知摘流控制器推进停服等待。
func (m *Manager) cleanupActiveMatch(matchID string) {
	am := m.activeMatches[matchID]
	if am == nil {
		return
	}
	delete(m.activeMatches, matchID)
	for _, c := range am.Attackers {
		if !c.IsBot && m.playerActiveMatch[c.Endpoint.UID] == matchID {
			delete(m.playerActiveMatch, c.Endpoint.UID)
		}
	}
	for _, c := range am.Defenders {
		if !c.IsBot && m.playerActiveMatch[c.Endpoint.UID] == matchID {
			delete(m.playerActiveMatch, c.Endpoint.UID)
		}
	}
	m.drain.OnActiveChanged(len(m.activeMatches))
}

// formatError 构造带天梯跨服前缀的统一格式化错误。
func (m *Manager) formatError(msg string, args ...interface{}) error {
	return fmt.Errorf("cross ladder: "+msg, args...)
}
