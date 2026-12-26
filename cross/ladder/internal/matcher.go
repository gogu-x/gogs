package internal

import (
	"math"
	"sort"
	"time"

	"github.com/gogu-x/gogs/cross/kit"
	"github.com/gogu-x/gogs/pb/cspb/pb_battle"
	"github.com/gogu-x/gogs/pb/cspb/pb_ladder"
)

// LadderCandidate 表示匹配票据或对局中的一名权威参战者（真人或怪物表补位机器人）。
type LadderCandidate struct {
	Endpoint        kit.Endpoint    // 玩家跨服回投定位（UID、区服 ID 与节点 ID；机器人为空值）。
	Name            string          // 玩家或机器人展示昵称。
	AppearanceID    int32           // 角色外观编号。
	RealmID         int32           // 当前修炼小境界编号。
	BracketID       int32           // 所属大境界赛区编号。
	Score           int32           // 入队或模拟时的天梯积分。
	Rank            int32           // 入队时的赛区排名（未上榜或机器人为 0）。
	WinRatePct      int32           // 入队时的赛季胜率百分比。
	WinStreak       int32           // 入队时的当前连胜场次。
	Role            *pb_battle.Role // 归属服编译好的权威战斗角色快照（机器人为 nil）。
	IsBot           bool            // 是否为等待超时后从怪物表补充的机器人。
	MonsterConfigID int32           // 机器人使用的 BattleMonsterCfg 配置编号（真人为 0）。
}

// MatchTicket 是天梯匹配池的通用排队单元：1v1 单排为 1 人票据，未来 3v3/5v5 可为 1~N 人散排或预组队票据。
type MatchTicket struct {
	TicketID       string               // 匹配票据唯一编号。
	Mode           pb_ladder.LadderMode // 对战模式（1v1 / 3v3 / 5v5）。
	TeamSize       int                  // 目标单方阵营人数（1 / 3 / 5）。
	BracketID      int32                // 锚点境界赛区编号（仅用于补位机器人挑怪回退，不参与真人匹配隔离）。
	TierID         int32                // 票据当前对应的小段位编号。
	MajorTier      int32                // 票据当前对应的大段位编号。
	OriginServerID uint32               // 票据来源游戏服区服 ID（单服模式下用于隔离）。
	RoomID         string               // 预组队关联的跨服房间编号，单排为空。
	Members        []*LadderCandidate   // 票据内包含的全部参战成员（撮合时保持同队不拆散）。
	AvgScore       int32                // 票据成员平均天梯积分。
	AvgRealmID     int32                // 票据成员平均修炼小境界编号（仅用于展示与机器人选怪）。
	EnqueuedAt     time.Time            // 票据进入匹配队列的时间戳。
	LastOpponents  map[uint64]struct{}  // 票据成员最近交手过的对手 UID 集合（用于降低连续撞车概率）。
}

// MatchedPair 表示一次撮合成功的双阵营对局名单（1v1 时每方 1 人，3v3/5v5 时每方 3/5 人）。
type MatchedPair struct {
	Mode      pb_ladder.LadderMode // 对战模式。
	BracketID int32                // 所属大境界赛区编号。
	Attackers []*LadderCandidate   // 进攻方全员列表。
	Defenders []*LadderCandidate   // 防守方全员列表。
	TicketIDs []string             // 参与本次撮合的票据编号列表。
}

// TryMatchTickets 在同一个 (mode, bracketID) 池内按配置阶段撮合匹配票据。
// 单服开关开启时仅在相同 OriginServerID 内撮合；支持 1v1 及 3v3/5v5 票据拼队与均分平衡。
func TryMatchTickets(
	pool []*MatchTicket,
	teamSize int,
	singleServerOnly bool,
	rule RuleSpec,
	now time.Time,
) (matched []MatchedPair, timedOut []*MatchTicket, remaining []*MatchTicket) {
	if len(pool) == 0 || teamSize <= 0 {
		return nil, nil, nil
	}
	timeoutDur := time.Duration(rule.MatchTimeoutSec) * time.Second
	active := make([]*MatchTicket, 0, len(pool))
	for _, t := range pool {
		if t == nil || len(t.Members) == 0 {
			continue
		}
		if timeoutDur > 0 && now.Sub(t.EnqueuedAt) >= timeoutDur {
			timedOut = append(timedOut, t)
			continue
		}
		active = append(active, t)
	}
	if len(active) == 0 {
		return nil, timedOut, nil
	}

	// 按入队时间升序优先撮合等待更久的票据。
	sort.SliceStable(active, func(i, j int) bool {
		return active[i].EnqueuedAt.Before(active[j].EnqueuedAt)
	})

	// 按单服隔离或全服共享分组。
	groups := make(map[uint32][]*MatchTicket)
	var groupKeys []uint32
	for _, t := range active {
		key := uint32(0)
		if singleServerOnly {
			key = t.OriginServerID
		}
		if _, exists := groups[key]; !exists {
			groupKeys = append(groupKeys, key)
		}
		groups[key] = append(groups[key], t)
	}
	sort.Slice(groupKeys, func(i, j int) bool { return groupKeys[i] < groupKeys[j] })

	for _, key := range groupKeys {
		g := groups[key]
		var gMatched []MatchedPair
		var gRem []*MatchTicket
		if teamSize == 1 {
			gMatched, gRem = matchSoloPairs(g, rule, now)
		} else {
			gMatched, gRem = matchTeamBundles(g, teamSize, rule, now)
		}
		matched = append(matched, gMatched...)
		remaining = append(remaining, gRem...)
	}
	return matched, timedOut, remaining
}

// matchStage 返回两张票据在当前等待时长下允许的匹配阶段（0=同小段位精准，1=同大段位/相邻段位扩圈，2=全段位兜底）。
func matchStage(a, b *MatchTicket, rule RuleSpec, now time.Time) int {
	waitA := now.Sub(a.EnqueuedAt).Seconds()
	waitB := now.Sub(b.EnqueuedAt).Seconds()
	wait := math.Max(waitA, waitB)
	if wait < float64(rule.ExactMatchSec) {
		return 0
	}
	if wait < float64(rule.BracketExpandSec) {
		return 1
	}
	return 2
}

// ticketsCompatible 按当前段位与积分差检查两张票据是否满足当前匹配阶段条件（不区分境界），并返回匹配优先级代价。
func ticketsCompatible(a, b *MatchTicket, rule RuleSpec, now time.Time) (bool, int32) {
	diff := a.AvgScore - b.AvgScore
	if diff < 0 {
		diff = -diff
	}
	tierDiff := a.TierID - b.TierID
	if tierDiff < 0 {
		tierDiff = -tierDiff
	}
	majorDiff := a.MajorTier - b.MajorTier
	if majorDiff < 0 {
		majorDiff = -majorDiff
	}
	stage := matchStage(a, b, rule, now)
	switch stage {
	case 0:
		// 精准匹配阶段：要求同小段位且分差在阈值内。
		if a.TierID != b.TierID || diff > rule.ExactScoreGap {
			return false, 0
		}
	case 1:
		// 扩圈匹配阶段：允许同大段位或相邻大段位且分差在扩圈阈值内。
		if majorDiff > 1 || diff > rule.ExpandScoreGap {
			return false, 0
		}
	default:
		// 全段位寻道阶段：不限制段位与分差，优先匹配段位和积分最接近者。
	}
	penalty := tierDiff*100 + diff
	// 精准匹配阶段尽量避免连续撞车同一对手。
	if stage == 0 && ticketsRecentlyFought(a, b) {
		penalty += 500
	}
	return true, penalty
}

// ticketsRecentlyFought 判断两张票据之间是否存在刚交手过的对手成员。
func ticketsRecentlyFought(a, b *MatchTicket) bool {
	for _, m := range b.Members {
		if _, ok := a.LastOpponents[m.Endpoint.UID]; ok {
			return true
		}
	}
	for _, m := range a.Members {
		if _, ok := b.LastOpponents[m.Endpoint.UID]; ok {
			return true
		}
	}
	return false
}

// matchSoloPairs 执行 1v1 双票据最优配对。
func matchSoloPairs(tickets []*MatchTicket, rule RuleSpec, now time.Time) ([]MatchedPair, []*MatchTicket) {
	used := make([]bool, len(tickets))
	var matched []MatchedPair
	for i := 0; i < len(tickets); i++ {
		if used[i] {
			continue
		}
		bestJ := -1
		var bestCost int32 = math.MaxInt32
		for j := i + 1; j < len(tickets); j++ {
			if used[j] {
				continue
			}
			ok, cost := ticketsCompatible(tickets[i], tickets[j], rule, now)
			if ok && cost < bestCost {
				bestCost = cost
				bestJ = j
			}
		}
		if bestJ >= 0 {
			used[i] = true
			used[bestJ] = true
			matched = append(matched, MatchedPair{
				Mode:      tickets[i].Mode,
				BracketID: tickets[i].BracketID,
				Attackers: append([]*LadderCandidate(nil), tickets[i].Members...),
				Defenders: append([]*LadderCandidate(nil), tickets[bestJ].Members...),
				TicketIDs: []string{tickets[i].TicketID, tickets[bestJ].TicketID},
			})
		}
	}
	var rem []*MatchTicket
	for i, t := range tickets {
		if !used[i] {
			rem = append(rem, t)
		}
	}
	return matched, rem
}

// matchTeamBundles 执行 3v3/5v5 票据拼队与双阵营均分平衡撮合（单张票据内成员不拆散）。
func matchTeamBundles(tickets []*MatchTicket, teamSize int, rule RuleSpec, now time.Time) ([]MatchedPair, []*MatchTicket) {
	used := make([]bool, len(tickets))
	var matched []MatchedPair
	need := teamSize * 2

	for i := 0; i < len(tickets); i++ {
		if used[i] || len(tickets[i].Members) > teamSize {
			continue
		}
		// 选定锚点票据 i，收集所有与其兼容的候选票据索引。
		candidates := []int{i}
		totalPlayers := len(tickets[i].Members)
		for j := i + 1; j < len(tickets); j++ {
			if used[j] || len(tickets[j].Members) > teamSize {
				continue
			}
			if ok, _ := ticketsCompatible(tickets[i], tickets[j], rule, now); ok {
				candidates = append(candidates, j)
				totalPlayers += len(tickets[j].Members)
			}
		}
		if totalPlayers < need {
			continue
		}
		// 贪心装箱：按票据人数降序尝试凑出两支恰好 teamSize 人的队伍，并平衡总分。
		atkIdx, defIdx, ok := packBalancedSides(tickets, candidates, teamSize)
		if !ok {
			continue
		}
		pair := MatchedPair{
			Mode:      tickets[i].Mode,
			BracketID: tickets[i].BracketID,
		}
		for _, idx := range atkIdx {
			used[idx] = true
			pair.Attackers = append(pair.Attackers, tickets[idx].Members...)
			pair.TicketIDs = append(pair.TicketIDs, tickets[idx].TicketID)
		}
		for _, idx := range defIdx {
			used[idx] = true
			pair.Defenders = append(pair.Defenders, tickets[idx].Members...)
			pair.TicketIDs = append(pair.TicketIDs, tickets[idx].TicketID)
		}
		matched = append(matched, pair)
	}

	var rem []*MatchTicket
	for i, t := range tickets {
		if !used[i] {
			rem = append(rem, t)
		}
	}
	return matched, rem
}

// packBalancedSides 将候选票据按人数降序贪心分配到攻防两阵营，保证人数严格等于 teamSize 且尽量平衡总分。
func packBalancedSides(tickets []*MatchTicket, candidates []int, teamSize int) ([]int, []int, bool) {
	ordered := append([]int(nil), candidates...)
	// 锚点放首位，其余按票据人数降序、入队先后排序，提高预组队装箱成功率。
	anchor := ordered[0]
	rest := ordered[1:]
	sort.SliceStable(rest, func(a, b int) bool {
		la, lb := len(tickets[rest[a]].Members), len(tickets[rest[b]].Members)
		if la != lb {
			return la > lb
		}
		return tickets[rest[a]].EnqueuedAt.Before(tickets[rest[b]].EnqueuedAt)
	})
	ordered = append([]int{anchor}, rest...)

	var atk, def []int
	var atkCount, defCount int
	var atkScore, defScore int64
	for _, idx := range ordered {
		sz := len(tickets[idx].Members)
		scoreSum := int64(tickets[idx].AvgScore) * int64(sz)
		canAtk := atkCount+sz <= teamSize
		canDef := defCount+sz <= teamSize
		if !canAtk && !canDef {
			continue
		}
		if canAtk && canDef {
			// 优先放入当前总分更低的一侧，平衡双方实力。
			if atkCount == 0 || (atkScore <= defScore) {
				atk = append(atk, idx)
				atkCount += sz
				atkScore += scoreSum
			} else {
				def = append(def, idx)
				defCount += sz
				defScore += scoreSum
			}
		} else if canAtk {
			atk = append(atk, idx)
			atkCount += sz
			atkScore += scoreSum
		} else {
			def = append(def, idx)
			defCount += sz
			defScore += scoreSum
		}
		if atkCount == teamSize && defCount == teamSize {
			return atk, def, true
		}
	}
	return nil, nil, false
}

// buildBotCandidate 从既有 BattleMonsterCfg 怪物表构造一名同境界补位机器人参战者。
func buildBotCandidate(realmID, bracketID, refScore int32, slot int) *LadderCandidate {
	monster := pickBotMonster(realmID, bracketID, slot)
	if monster == nil {
		return nil
	}
	name, appearance := botDisplayName(monster.CfgID, slot)
	botRealm := monster.CultivationRealmID
	if botRealm <= 0 {
		botRealm = realmID
	}
	botScore := refScore
	if botScore < 0 {
		botScore = 0
	}
	return &LadderCandidate{
		Name:            name,
		AppearanceID:    appearance,
		RealmID:         botRealm,
		BracketID:       bracketID,
		Score:           botScore,
		Rank:            0,
		WinRatePct:      50,
		WinStreak:       0,
		IsBot:           true,
		MonsterConfigID: monster.CfgID,
	}
}

// TryBackfillWithBots 在真人撮合结束后，为等待时长达到 BotFillSec 的剩余票据从怪物表补充机器人成局。
// 1v1 直接为超期真人补 1 名机器人对手；3v3/5v5 会先合并同区服同赛区已等待的真人，再以机器人补齐双方空位。
func TryBackfillWithBots(
	remaining []*MatchTicket,
	teamSize int,
	singleServerOnly bool,
	rule RuleSpec,
	now time.Time,
) (matched []MatchedPair, left []*MatchTicket) {
	if len(remaining) == 0 || teamSize <= 0 || rule.BotFillSec <= 0 {
		return nil, remaining
	}
	botAfter := time.Duration(rule.BotFillSec) * time.Second

	// 按单服隔离或全跨服共享分组处理。
	groups := make(map[uint32][]*MatchTicket)
	var groupKeys []uint32
	for _, t := range remaining {
		if t == nil || len(t.Members) == 0 {
			continue
		}
		key := uint32(0)
		if singleServerOnly {
			key = t.OriginServerID
		}
		if _, exists := groups[key]; !exists {
			groupKeys = append(groupKeys, key)
		}
		groups[key] = append(groups[key], t)
	}
	sort.Slice(groupKeys, func(i, j int) bool { return groupKeys[i] < groupKeys[j] })

	for _, key := range groupKeys {
		g := groups[key]
		sort.SliceStable(g, func(i, j int) bool {
			return g[i].EnqueuedAt.Before(g[j].EnqueuedAt)
		})
		used := make([]bool, len(g))
		for i, anchor := range g {
			if used[i] || now.Sub(anchor.EnqueuedAt) < botAfter {
				continue
			}
			// 确认怪物表存在可用怪物，缺失时保留在队列等待真人或超时。
			if pickBotMonster(anchor.AvgRealmID, anchor.BracketID, i) == nil {
				continue
			}

			var atk []*LadderCandidate
			var def []*LadderCandidate
			var ticketIDs []string

			used[i] = true
			atk = append(atk, anchor.Members...)
			ticketIDs = append(ticketIDs, anchor.TicketID)

			// 多人模式下优先把同组其余真人也拉入本局，减少空位机器人数量。
			if teamSize > 1 {
				for j := i + 1; j < len(g); j++ {
					if used[j] {
						continue
					}
					sz := len(g[j].Members)
					if len(atk)+sz <= teamSize {
						used[j] = true
						atk = append(atk, g[j].Members...)
						ticketIDs = append(ticketIDs, g[j].TicketID)
					} else if len(def)+sz <= teamSize {
						used[j] = true
						def = append(def, g[j].Members...)
						ticketIDs = append(ticketIDs, g[j].TicketID)
					}
				}
			}

			botSlot := int(now.Unix()) + i
			for len(atk) < teamSize {
				bot := buildBotCandidate(anchor.AvgRealmID, anchor.BracketID, anchor.AvgScore, botSlot)
				if bot == nil {
					break
				}
				botSlot++
				atk = append(atk, bot)
			}
			for len(def) < teamSize {
				bot := buildBotCandidate(anchor.AvgRealmID, anchor.BracketID, anchor.AvgScore, botSlot)
				if bot == nil {
					break
				}
				botSlot++
				def = append(def, bot)
			}
			if len(atk) == teamSize && len(def) == teamSize {
				matched = append(matched, MatchedPair{
					Mode:      anchor.Mode,
					BracketID: anchor.BracketID,
					Attackers: atk,
					Defenders: def,
					TicketIDs: ticketIDs,
				})
			}
		}
		for i, t := range g {
			if !used[i] {
				left = append(left, t)
			}
		}
	}
	return matched, left
}
