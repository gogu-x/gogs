package actor

import (
	"time"

	"github.com/gogu-x/gogs/cross/kit"
	"github.com/gogu-x/gogs/cross/room/internal/contract"
	"github.com/gogu-x/gogs/def"
	"github.com/gogu-x/gogs/pb/cspb/pb_battle"
	"github.com/gogu-x/gogs/pb/cspb/pb_room"
	"github.com/gogu-x/gogs/pb/sspb"
	"github.com/gogu-x/tree"
	"github.com/gogu-x/tree/timer"
	"github.com/gogu-x/tree/tlog"
	"google.golang.org/protobuf/proto"
)

const (
	roomMailboxSize    = 256
	defaultMaxMembers  = 4
	defaultIdleTimeout = 30 * time.Minute
	roomIdleTimer      = timer.TimerType(1)
	roomTimerChanLen   = 16
)

// ActorStopped 通知所属玩法管理器清理已结束的底层房间登记。
type ActorStopped struct {
	RoomID string
	PID    tree.PID
}

// SnapshotChanged 通知所属玩法管理器刷新该房间当前的招募与成员摘要快照。
type SnapshotChanged struct {
	RoomID   string
	Snapshot *pb_room.RoomSnapshot
}

// Params 定义启动单个底层房间 RoomActor 所需的参数。
type Params struct {
	RoomID        string
	RoomCode      string
	PlayKey       string
	StageID       string
	Mode          pb_room.RoomMode
	MaxMembers    uint32
	AutoStart     bool
	PublicRecruit bool
	Creator       *sspb.CrossMemberProfile
	Gameplay      contract.Gameplay
	ManagerPID    tree.PID
	Notifier      kit.Notifier
	IdleTimeout   time.Duration
}

type memberSlot struct {
	endpoint kit.Endpoint
	name     string
	ready    bool
	role     *pb_battle.Role
}

type autoStartMsg struct{}
type idleTimeoutMsg struct{}

// RoomActor 是底层通用房间实例 Actor，同时支撑单人自动开局（AutoStart）与多人组队准备生命周期。
type RoomActor struct {
	router        tree.Router
	p             Params
	self          tree.PID
	phase         pb_room.RoomPhase
	leaderUID     uint64
	maxMembers    uint32
	publicRecruit bool
	members       []memberSlot
	timer         *timer.TimeWheel
	released      bool
}

// NewRoomActor 根据参数构造底层房间 Actor。
func NewRoomActor(p Params) *RoomActor {
	maxMembers := p.MaxMembers
	publicRecruit := p.PublicRecruit
	if p.Mode == pb_room.RoomMode_ROOM_MODE_SOLO {
		maxMembers = 1
		publicRecruit = false
	} else if maxMembers == 0 {
		maxMembers = defaultMaxMembers
	}
	if p.IdleTimeout <= 0 {
		p.IdleTimeout = defaultIdleTimeout
	}
	initialPhase := pb_room.RoomPhase_ROOM_PHASE_WAITING
	if p.AutoStart {
		initialPhase = pb_room.RoomPhase_ROOM_PHASE_PLAYING
		publicRecruit = false
	}
	actor := &RoomActor{
		p:             p,
		phase:         initialPhase,
		maxMembers:    maxMembers,
		publicRecruit: publicRecruit,
	}
	if ep, ok := kit.EndpointFromProto(p.Creator.GetEndpoint()); ok {
		actor.leaderUID = ep.UID
		var clonedRole *pb_battle.Role
		if p.Creator.GetRole() != nil {
			clonedRole = proto.Clone(p.Creator.GetRole()).(*pb_battle.Role)
		}
		actor.members = []memberSlot{{
			endpoint: ep,
			name:     p.Creator.GetName(),
			ready:    true,
			role:     clonedRole,
		}}
	}
	return actor
}

// InitialSnapshot 根据参数构造房间首帧快照，供玩法管理器同步回包。
func InitialSnapshot(p Params) *pb_room.RoomSnapshot {
	return NewRoomActor(p).snapshot()
}

// Name 返回底层房间 Actor 的跨进程直达注册名。
func (a *RoomActor) Name() string {
	return def.CrossRoomActorName(a.p.RoomID)
}

// MailboxSize 返回底层房间 Actor 的邮箱容量。
func (a *RoomActor) MailboxSize() int {
	return roomMailboxSize
}

// OnInit 初始化席位路由、挂载具体玩法局内路由、启动空闲定时器，并在单人直开模式下投递首条开局消息。
func (a *RoomActor) OnInit(ctx tree.Context) {
	a.self = ctx.Self()
	a.registerMessages()
	a.initTimer()
	a.resetIdleTimer()
	if a.p.AutoStart {
		// 放入自身邮箱首条执行，避免阻塞外层玩法管理器的 SpawnOne。
		tree.Send(a.self, &autoStartMsg{})
	}
}

// OnStop 停止房间持有的时间轮资源。
func (a *RoomActor) OnStop(_ tree.Context) {
	a.stopTimer()
}

// HandleMessage 将收到的邮箱消息委托给已注册的类型路由分发。
func (a *RoomActor) HandleMessage(ctx tree.Context, msg interface{}) {
	a.router.Route(ctx, msg)
}

// RoomID 返回当前房间的唯一自路由编号。
func (a *RoomActor) RoomID() string { return a.p.RoomID }

// PlayKey 返回当前房间归属的具体玩法标识。
func (a *RoomActor) PlayKey() string { return a.p.PlayKey }

// StageID 返回当前房间绑定的关卡编号。
func (a *RoomActor) StageID() string { return a.p.StageID }

// Mode 返回当前房间的进入模式（单人或组队）。
func (a *RoomActor) Mode() pb_room.RoomMode { return a.p.Mode }

// Phase 返回当前房间所处的生命周期阶段。
func (a *RoomActor) Phase() pb_room.RoomPhase { return a.phase }

// LeaderUID 返回当前房主（队长）的玩家 UID。
func (a *RoomActor) LeaderUID() uint64 { return a.leaderUID }

// Members 返回当前房间全体成员的只读副本切片。
func (a *RoomActor) Members() []contract.Member {
	out := make([]contract.Member, 0, len(a.members))
	for i := range a.members {
		out = append(out, a.toContractMember(&a.members[i]))
	}
	return out
}

// Member 按玩家 UID 查询房间内成员的只读视图。
func (a *RoomActor) Member(uid uint64) (contract.Member, bool) {
	idx := a.memberIndex(uid)
	if idx < 0 {
		return contract.Member{}, false
	}
	return a.toContractMember(&a.members[idx]), true
}

// Touch 刷新房间的空闲超时回收计时器。
func (a *RoomActor) Touch() {
	a.resetIdleTimer()
}

// Broadcast 向房间全体成员按各自归属的 Game 节点聚合推送一条通知消息。
func (a *RoomActor) Broadcast(msg proto.Message) error {
	if a.p.Notifier == nil || len(a.members) == 0 || msg == nil {
		return nil
	}
	return kit.Broadcast(a.p.Notifier, a.endpoints(), msg)
}

// Close 由挂载玩法在局内通关或终止时主动结束并销毁当前房间。
func (a *RoomActor) Close(ctx tree.Context) {
	a.finish(ctx)
}

// toContractMember 将内部成员槽位复制为对外只读视图。
func (a *RoomActor) toContractMember(m *memberSlot) contract.Member {
	var roleCopy *pb_battle.Role
	if m.role != nil {
		roleCopy = proto.Clone(m.role).(*pb_battle.Role)
	}
	return contract.Member{
		Endpoint: m.endpoint,
		Name:     m.name,
		Ready:    m.ready,
		IsLeader: m.endpoint.UID == a.leaderUID,
		Role:     roleCopy,
	}
}

// initTimer 初始化房间时间轮并注册空闲回收回调。
func (a *RoomActor) initTimer() {
	a.timer = timer.NewTimeWheel(roomTimerChanLen, a.self)
	a.timer.Register(roomIdleTimer, a.onIdleTimer)
}

// onIdleTimer 将空闲到期信号投递回房间邮箱串行处理。
func (a *RoomActor) onIdleTimer(interface{}) {
	if !tree.TrySend(a.self, &idleTimeoutMsg{}) && a.timer != nil {
		a.timer.After(roomIdleTimer, time.Millisecond, nil)
	}
}

// resetIdleTimer 在房间发生有效交互后刷新空闲回收倒计时。
func (a *RoomActor) resetIdleTimer() {
	if a.timer == nil || a.p.IdleTimeout <= 0 {
		return
	}
	a.timer.Cancel(roomIdleTimer)
	a.timer.After(roomIdleTimer, a.p.IdleTimeout, nil)
}

// stopTimer 停止并释放房间时间轮。
func (a *RoomActor) stopTimer() {
	if a.timer != nil {
		a.timer.Stop()
		a.timer = nil
	}
}

// memberIndex 按玩家 UID 查找成员在房间切片中的下标，不存在时返回 -1。
func (a *RoomActor) memberIndex(uid uint64) int {
	for i := range a.members {
		if a.members[i].endpoint.UID == uid {
			return i
		}
	}
	return -1
}

// endpoints 收集当前房间内全体成员的归属服回投定位。
func (a *RoomActor) endpoints() []kit.Endpoint {
	out := make([]kit.Endpoint, 0, len(a.members))
	for i := range a.members {
		out = append(out, a.members[i].endpoint)
	}
	return out
}

// snapshot 生成当前房间公共状态的只读协议快照副本。
func (a *RoomActor) snapshot() *pb_room.RoomSnapshot {
	members := make([]*pb_room.RoomMember, 0, len(a.members))
	for i := range a.members {
		m := &a.members[i]
		var roleCopy *pb_battle.Role
		if m.role != nil {
			roleCopy = proto.Clone(m.role).(*pb_battle.Role)
		}
		members = append(members, &pb_room.RoomMember{
			Uid:            m.endpoint.UID,
			OriginServerId: uint32(m.endpoint.Source.ServerID),
			Name:           m.name,
			Ready:          m.ready,
			Role:           roleCopy,
		})
	}
	return &pb_room.RoomSnapshot{
		RoomId:        a.p.RoomID,
		RoomCode:      a.p.RoomCode,
		StageId:       a.p.StageID,
		Mode:          a.p.Mode,
		Phase:         a.phase,
		LeaderUid:     a.leaderUID,
		MaxMembers:    a.maxMembers,
		PublicRecruit: a.publicRecruit && a.phase == pb_room.RoomPhase_ROOM_PHASE_WAITING,
		Members:       members,
	}
}

// syncManagerSnapshot 向所属玩法管理器同步最新房间快照，供公开招募列表零阻塞读取。
func (a *RoomActor) syncManagerSnapshot(snap *pb_room.RoomSnapshot) {
	if a.p.ManagerPID.ID != 0 && snap != nil {
		tree.Send(a.p.ManagerPID, &SnapshotChanged{
			RoomID:   a.p.RoomID,
			Snapshot: proto.Clone(snap).(*pb_room.RoomSnapshot),
		})
	}
}

// broadcastSnapshot 按成员归属 Game 节点聚合广播最新房间快照，并同步给外层管理器。
func (a *RoomActor) broadcastSnapshot() {
	snap := a.snapshot()
	a.syncManagerSnapshot(snap)
	if err := a.Broadcast(&pb_room.RoomNtf{Room: snap}); err != nil && tlog.Log != nil {
		tlog.Log.Warn("[cross/room] 广播房间状态失败, roomID=%v play=%v err=%v", a.p.RoomID, a.p.PlayKey, err)
	}
}

// finish 幂等地关闭当前房间，触发玩法清理回调、通知所属玩法管理器注销登记并退出 Actor。
func (a *RoomActor) finish(ctx tree.Context) {
	if a.released {
		return
	}
	a.released = true
	a.phase = pb_room.RoomPhase_ROOM_PHASE_FINISHED
	a.stopTimer()
	if a.p.Gameplay != nil {
		a.p.Gameplay.OnClose(ctx, a)
	}
	if a.p.ManagerPID.ID != 0 {
		tree.Send(a.p.ManagerPID, &ActorStopped{RoomID: a.p.RoomID, PID: a.self})
	}
	ctx.Stop()
}
