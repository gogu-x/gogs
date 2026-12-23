package play

import (
	"time"

	"github.com/gogu-x/gogs/cross/room"
	"github.com/gogu-x/gogs/pb/cspb/pb_multirealm"
	"github.com/gogu-x/tree"
	"github.com/gogu-x/tree/tlog"
)

const engageLockTTL = 8 * time.Second

type pendingJoin struct {
	uid   uint64
	reply *tree.Envelope
}

type pointRecord struct {
	spec            *mapPointSpec
	pointID         int32
	status          pb_multirealm.MultiRealmPointStatus
	engagingUID     uint64
	engagedAt       time.Time
	activeBattleID  string
	winningBattleID string
	fighters        map[uint64]bool
	rewardedUIDs    map[uint64]bool
	pendingJoins    []pendingJoin
}

type memberProgress struct {
	fightingPointID     int32
	lastAttackedPointID int32
}

// Instance 承载单局多人秘境（单人直开与多人组队通用）挂载在底层 RoomActor 内的地图迷雾与点位状态。
type Instance struct {
	host             room.Host
	realmID          string
	originServerID   int
	singleServerOnly bool
	started          bool
	layout           *realmLayoutSpec
	pointOrder       []int32
	points           map[int32]*pointRecord
	memberStates     map[uint64]*memberProgress
}

// New 构造单局秘境的局内玩法实例。
func New(realmID string, originServerID int, singleServerOnly bool) *Instance {
	return &Instance{
		realmID:          realmID,
		originServerID:   originServerID,
		singleServerOnly: singleServerOnly,
		points:           make(map[int32]*pointRecord),
		memberStates:     make(map[uint64]*memberProgress),
	}
}

// ensureMemberProgress 获取或初始化指定队员在地图上的交战与落点记录。
func (m *Instance) ensureMemberProgress(uid uint64) *memberProgress {
	ms := m.memberStates[uid]
	if ms == nil {
		ms = &memberProgress{}
		m.memberStates[uid] = ms
	}
	return ms
}

// initFromLayout 根据配置表初始化整张秘境地图点位与起始视野。
func (m *Instance) initFromLayout(layout *realmLayoutSpec) {
	m.layout = layout
	m.pointOrder = nil
	m.points = make(map[int32]*pointRecord)
	if m.host != nil {
		for _, member := range m.host.Members() {
			m.ensureMemberProgress(member.Endpoint.UID)
		}
	}
	if layout == nil {
		return
	}
	m.pointOrder = append(m.pointOrder, layout.orderedIDs...)
	for _, id := range layout.orderedIDs {
		spec := layout.points[id]
		status := pb_multirealm.MultiRealmPointStatus_MULTI_REALM_POINT_STATUS_HIDDEN
		if !spec.isChest() && spec.within(layout.centerX, layout.centerY, layout.initialRadius) {
			status = pb_multirealm.MultiRealmPointStatus_MULTI_REALM_POINT_STATUS_VISIBLE
		}
		m.points[id] = &pointRecord{
			spec:         spec,
			pointID:      id,
			status:       status,
			rewardedUIDs: make(map[uint64]bool),
		}
	}
}

// revealAround 在战斗点首次击败后揭开其周围半径内的隐藏怪物、首领与秘藏宝箱。
func (m *Instance) revealAround(cleared *pointRecord) {
	if m.layout == nil || cleared == nil || cleared.spec == nil || cleared.spec.isChest() {
		return
	}
	cx, cy := cleared.spec.x, cleared.spec.y
	for _, rec := range m.points {
		if rec == nil || rec.spec == nil || rec.status != pb_multirealm.MultiRealmPointStatus_MULTI_REALM_POINT_STATUS_HIDDEN {
			continue
		}
		radius := m.layout.revealRadius
		if rec.spec.isChest() {
			radius = m.layout.chestRadius
		}
		if rec.spec.within(cx, cy, radius) {
			rec.status = pb_multirealm.MultiRealmPointStatus_MULTI_REALM_POINT_STATUS_VISIBLE
		}
	}
}

// primaryFighterUID 选取点位当前交战的主展示队员 UID（优先发起者）。
func primaryFighterUID(rec *pointRecord) uint64 {
	if rec == nil {
		return 0
	}
	if rec.engagingUID != 0 && (len(rec.fighters) == 0 || rec.fighters[rec.engagingUID]) {
		return rec.engagingUID
	}
	var chosen uint64
	for uid := range rec.fighters {
		if chosen == 0 || uid < chosen {
			chosen = uid
		}
	}
	return chosen
}

// snapshot 生成当前秘境公共地图状态的协议快照副本（不下发尚未揭雾的隐藏点位与已领宝箱）。
func (m *Instance) snapshot() *pb_multirealm.MultiRealmState {
	roomID := ""
	if m.host != nil {
		roomID = m.host.RoomID()
	}
	var centerX, centerY, initialRadius, revealRadius int32
	if m.layout != nil {
		centerX = m.layout.centerX
		centerY = m.layout.centerY
		initialRadius = m.layout.initialRadius
		revealRadius = m.layout.revealRadius
	}
	var clearedMonsters, totalMonsters int32
	pts := make([]*pb_multirealm.MultiRealmPoint, 0, len(m.pointOrder))
	for _, id := range m.pointOrder {
		rec := m.points[id]
		if rec == nil {
			continue
		}
		isChest := rec.spec.isChest()
		if !isChest {
			totalMonsters++
			if rec.status == pb_multirealm.MultiRealmPointStatus_MULTI_REALM_POINT_STATUS_CLEARED {
				clearedMonsters++
			}
		}
		if rec.status == pb_multirealm.MultiRealmPointStatus_MULTI_REALM_POINT_STATUS_HIDDEN {
			continue
		}
		if isChest && rec.status == pb_multirealm.MultiRealmPointStatus_MULTI_REALM_POINT_STATUS_CLEARED {
			continue
		}
		var x, y, monsterID, rewardID int32
		var rewardCount int64
		var name string
		if rec.spec != nil {
			x = rec.spec.x
			y = rec.spec.y
			monsterID = rec.spec.monsterID
			rewardID = rec.spec.rewardID
			rewardCount = rec.spec.rewardCount
			name = rec.spec.name
		}
		pts = append(pts, &pb_multirealm.MultiRealmPoint{
			PointId:        rec.pointID,
			Status:         rec.status,
			ActiveBattleId: rec.activeBattleID,
			X:              x,
			Y:              y,
			MonsterId:      monsterID,
			Chest:          isChest,
			Boss:           rec.spec.isBoss(),
			Name:           name,
			RewardId:       rewardID,
			RewardCount:    rewardCount,
			FightingUid:    primaryFighterUID(rec),
			FighterCount:   uint32(len(rec.fighters)),
		})
	}

	var memberStates []*pb_multirealm.MultiRealmMemberState
	if m.host != nil {
		for _, member := range m.host.Members() {
			ms := m.ensureMemberProgress(member.Endpoint.UID)
			memberStates = append(memberStates, &pb_multirealm.MultiRealmMemberState{
				Uid:                 member.Endpoint.UID,
				FightingPointId:     ms.fightingPointID,
				LastAttackedPointId: ms.lastAttackedPointID,
			})
		}
	}

	return &pb_multirealm.MultiRealmState{
		RoomId:          roomID,
		RealmId:         m.realmID,
		Points:          pts,
		CenterX:         centerX,
		CenterY:         centerY,
		InitialRadius:   initialRadius,
		RevealRadius:    revealRadius,
		ClearedMonsters: clearedMonsters,
		TotalMonsters:   totalMonsters,
		MemberStates:    memberStates,
	}
}

// broadcastState 通过底层房间宿主向房内全体成员按归属 Game 节点聚合广播秘境状态。
func (m *Instance) broadcastState() {
	if m.host == nil {
		return
	}
	err := m.host.Broadcast(&pb_multirealm.MultiRealmStateNtf{State: m.snapshot()})
	if err != nil && tlog.Log != nil {
		tlog.Log.Warn("[cross/multirealm] 广播秘境状态失败, roomID=%v realmID=%v err=%v",
			m.host.RoomID(), m.realmID, err)
	}
}
