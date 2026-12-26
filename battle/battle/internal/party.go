package internal

import (
	"fmt"
	"google.golang.org/protobuf/proto"

	"github.com/gogu-x/gogs/battle/battle/internal/engine"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
	common "github.com/gogu-x/gogs/pb/cspb/pb_common"
	"github.com/gogu-x/tree"
	"github.com/gogu-x/tree/tlog"
)

// Member 保存玩家的回投节点、所属阵营和可操作单位，战报重投也按此名单分发。
type Member struct {
	UID     uint64        // 玩家编号。
	Source  Source        // 归属 Game 节点。
	Team    pb.BattleTeam // 所属阵营（PVE 为进攻方，PVP 可为进攻或防守方）。
	UnitIDs []string      // 本场可控的单位实例编号。
}

// member 按玩家编号查找参战成员。
func (a *BattleActor) member(uid uint64) *Member {
	for i := range a.members {
		if a.members[i].UID == uid {
			return &a.members[i]
		}
	}
	return nil
}

// isPVPRoster 报告本场是否是以 InitialMembers 传入双阵营真人名单的 NvN PVP 对局。
func (a *BattleActor) isPVPRoster() bool {
	return a.p.Request.GetBattleType() == pb.BattleType_BATTLE_TYPE_PVP &&
		len(a.p.Request.GetInitialMembers()) > 0
}

// initMembers 根据创建请求登记参战成员和可控制单位。
func (a *BattleActor) initMembers() {
	a.offers = make(map[string][]*pb.BattleGrant)
	a.roles = make(map[string]*pb.Role)
	if a.isPVPRoster() {
		a.members = make([]Member, 0, len(a.p.Request.GetInitialMembers()))
		for _, m := range a.p.Request.GetInitialMembers() {
			if m == nil || m.GetMonsterConfigId() > 0 || m.GetUid() == 0 || m.GetRole() == nil {
				continue
			}
			team := m.GetTeam()
			if team == pb.BattleTeam_BATTLE_TEAM_UNSPECIFIED {
				team = pb.BattleTeam_BATTLE_TEAM_ATTACKER
			}
			unitID := fmt.Sprintf("player-%d-%s", m.GetUid(), m.GetRole().GetRoleId())
			a.roles[unitID] = proto.Clone(m.GetRole()).(*pb.Role)
			a.members = append(a.members, Member{
				UID:     m.GetUid(),
				Source:  Source{ServerID: int(m.GetServerId()), NodeID: int(m.GetNodeId())},
				Team:    team,
				UnitIDs: []string{unitID},
			})
		}
		return
	}
	member := Member{UID: a.p.UID, Source: a.p.Source, Team: pb.BattleTeam_BATTLE_TEAM_ATTACKER}
	for _, role := range a.p.Request.GetAttackerRoles() {
		a.roles[role.GetRoleId()] = proto.Clone(role).(*pb.Role)
		member.UnitIDs = append(member.UnitIDs, role.GetRoleId())
	}
	a.members = []Member{member}
}

// notifyAdmissionFailure 向成员所在玩法服通知入场失败原因。
func (a *BattleActor) notifyAdmissionFailure(source Source, uid uint64, code common.ErrCode) {
	msg := &pb.BattleAdmissionFailedNtf{BattleId: a.p.BattleID, Uid: uid, Code: code}
	if err := a.p.Notifier.Notify(source, msg); err != nil {
		tlog.Log.Warn("[战斗/notifyAdmissionFailure] 入场失败通知投递失败, pid=%v err=%v", uid, err)
	}
}

// failCreation 通知全部初始成员释放本次创建状态（按 UID 去重）。
func (a *BattleActor) failCreation() {
	notified := make(map[uint64]bool)
	if a.p.UID != 0 {
		notified[a.p.UID] = true
		a.notifyAdmissionFailure(a.p.Source, a.p.UID, common.ErrCode_BATTLE_CREATE_FAILED)
	}
	for _, m := range a.p.Request.GetInitialMembers() {
		if m == nil || m.GetUid() == 0 || notified[m.GetUid()] {
			continue
		}
		notified[m.GetUid()] = true
		a.notifyAdmissionFailure(Source{ServerID: int(m.GetServerId()), NodeID: int(m.GetNodeId())}, m.GetUid(), common.ErrCode_BATTLE_CREATE_FAILED)
	}
}

// join 仅在本场邮箱内变更名单，校验玩法与玩家当前层数后才接入角色。
func (a *BattleActor) join(ctx tree.Context, req *pb.StartBattleReq) {
	source := Source{ServerID: int(req.GetServerID()), NodeID: int(req.GetSourceNodeId())}
	uid := req.GetUID()
	reject := func() { a.notifyAdmissionFailure(source, uid, common.ErrCode_INVALID_BATTLE_REQUEST) }
	if req.GetJoinBattleId() != a.p.BattleID || a.live == nil || a.p.Battle == nil || a.released {
		reject()
		return
	}
	original := a.p.Request
	if original.GetBattleType() == pb.BattleType_BATTLE_TYPE_PVP {
		// PVP 只允许既有参战成员（来自其归属 Game 节点）请求权威快照重同步，绝不新增参战者。
		m := a.member(uid)
		if m == nil || source != m.Source {
			reject()
			return
		}
		if a.advanceLive(ctx) {
			a.sendSnapshot(*m, true)
		}
		return
	}
	if original.GetBattleType() == pb.BattleType_BATTLE_TYPE_REALM {
		// 私有秘境仅接受原玩家、原节点和原怪物点的快照同步，绝不新增参战成员。
		if uid != a.p.UID || source != a.p.Source || req.GetBattleType() != original.GetBattleType() ||
			req.GetRealmId() != original.GetRealmId() || req.GetRealmPointId() != original.GetRealmPointId() ||
			req.GetMonsterGroupConfigId() != original.GetMonsterGroupConfigId() || a.member(uid) == nil ||
			req.GetAllowJoin() || len(req.GetInitialMembers()) != 0 {
			reject()
			return
		}
	} else if !original.GetAllowJoin() || req.GetBattleType() == pb.BattleType_BATTLE_TYPE_REALM {
		reject()
		return
	} else if original.GetBattleType() == pb.BattleType_BATTLE_TYPE_MULTI_REALM {
		if req.GetRoomId() != original.GetRoomId() || req.GetRealmId() != original.GetRealmId() ||
			req.GetRealmPointId() != original.GetRealmPointId() {
			reject()
			return
		}
	}
	if m := a.member(uid); m != nil {
		if source != m.Source {
			reject()
			return
		}
		if a.advanceLive(ctx) {
			a.sendSnapshot(*m, true)
		}
		return
	}
	if len(req.GetAttackerRoles()) != 1 || req.GetBattleType() != a.p.Request.GetBattleType() || req.GetMonsterGroupConfigId() != a.p.Request.GetMonsterGroupConfigId() {
		reject()
		return
	}
	if !a.advanceLive(ctx) {
		reject()
		return
	}
	if err := a.addMember(&pb.InitialBattleMember{Uid: uid, Role: req.GetAttackerRoles()[0], ServerId: req.GetServerID(), NodeId: req.GetSourceNodeId()}, true); err != nil {
		reject()
		return
	}
	// 已在场的玩家按序收到新增单位事件；新玩家以当前血量快照为起点。
	events := a.p.Battle.Flush()
	a.pushLiveEventsTo(a.members[:len(a.members)-1], events)
	a.sendSnapshot(a.members[len(a.members)-1], true)
	if a.p.Battle.InputDone() {
		a.completeLive(ctx)
		return
	}
	a.scheduleStatus()
}

// sendSnapshot 下发当前全场血量，但只交付收件人自己的操作权限。
func (a *BattleActor) sendSnapshot(m Member, baseline bool) {
	b := a.p.Battle
	msg := &pb.BattleCreatedNtf{BattleId: a.p.BattleID, Uid: m.UID, Units: b.UnitResults()}
	cursor, elapsedMS := b.SnapshotCursor()
	msg.CurrentMs = elapsedMS
	if baseline {
		msg.SnapshotSequence = cursor
		msg.Statuses = b.StatusSnapshot()
	}
	for _, control := range b.Controls() {
		if m.owns(control.GetUnitId()) {
			control.AvailableGrants = append([]*pb.BattleGrant(nil), a.offers[control.GetUnitId()]...)
			msg.Controls = append(msg.Controls, control)
		}
	}
	if err := a.p.Notifier.Notify(m.Source, msg); err != nil {
		tlog.Log.Warn("[战斗/sendSnapshot] 快照投递失败, pid=%v err=%v", m.UID, err)
	}
}

// owns 检查该成员是否拥有指定单位。
func (m Member) owns(id string) bool {
	for _, owned := range m.UnitIDs {
		if owned == id {
			return true
		}
	}
	return false
}

// pushMemberEvents 按顺序向成员投递战斗事件。
func (a *BattleActor) pushMemberEvents(m Member, events []*pb.BattleEvent) {
	for _, event := range events {
		msg := &pb.BattleActionNtf{BattleId: a.p.BattleID, Uid: m.UID, Event: event}
		if err := a.p.Notifier.Notify(m.Source, msg); err != nil {
			tlog.Log.Warn("[战斗/pushMemberEvents] 过程投递失败, pid=%v err=%v", m.UID, err)
		}
	}
}

// addMember 从权威角色快照创建单位，初始成员与增援使用同一套归属和校验。
func (a *BattleActor) addMember(m *pb.InitialBattleMember, started bool) error {
	uid := m.GetUid()
	if uid == 0 || m.GetRole() == nil || m.GetServerId() == 0 || m.GetNodeId() == 0 || a.member(uid) != nil {
		return fmt.Errorf("无效参战成员 %d", uid)
	}
	config, err := engine.BuildEncounterRole(m.GetRole(), a.p.Request.GetBattleType())
	if err != nil {
		return err
	}
	config.OwnerUID = uid
	config.InstanceID = fmt.Sprintf("player-%d-%s", uid, config.InstanceID)
	if err := a.p.Battle.AddAttacker(config, started); err != nil {
		return err
	}
	a.roles[config.InstanceID] = proto.Clone(m.GetRole()).(*pb.Role)
	a.members = append(a.members, Member{UID: uid, Source: Source{ServerID: int(m.GetServerId()), NodeID: int(m.GetNodeId())}, Team: pb.BattleTeam_BATTLE_TEAM_ATTACKER, UnitIDs: []string{config.InstanceID}})
	return nil
}
