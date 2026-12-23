package internal

import (
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"sort"
	"time"

	"github.com/gogu-x/gogs/cross/kit"
	"github.com/gogu-x/gogs/cross/room/internal/actor"
	"github.com/gogu-x/gogs/cross/room/internal/contract"
	"github.com/gogu-x/gogs/def"
	gameevent "github.com/gogu-x/gogs/game/event"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
	"github.com/gogu-x/gogs/pb/cspb/pb_room"
	"github.com/gogu-x/gogs/pb/sspb"
	"github.com/gogu-x/tree"
	"github.com/gogu-x/tree/tlog"
	"github.com/google/uuid"
	"google.golang.org/protobuf/proto"
)

// SpawnSpec 描述具体玩法向底层房间注册表申请创建一个房间实例的参数。
type SpawnSpec struct {
	PlayKey       string
	StageID       string
	Mode          pb_room.RoomMode
	MaxMembers    uint32
	AutoStart     bool
	PublicRecruit bool
	Creator       *sspb.CrossMemberProfile
	Gameplay      contract.Gameplay
}

// Registry 是供各跨服玩法管理 Actor 内嵌复用的底层房间实例注册表与摘流控制器。
type Registry struct {
	playKey     string
	serverID    int
	nodeID      int
	idleTimeout time.Duration
	notifier    kit.Notifier
	active      map[string]tree.PID
	snapshots   map[string]*pb_room.RoomSnapshot
	codeIndex   map[string]string
	drain       kit.DrainTracker
}

// NewRegistry 为指定玩法创建底层房间实例注册表。
func NewRegistry(playKey string, serverID, nodeID int, notifier kit.Notifier, idleTimeout time.Duration) *Registry {
	if notifier == nil {
		notifier = kit.NewNATSNotifier()
	}
	return &Registry{
		playKey:     playKey,
		serverID:    serverID,
		nodeID:      nodeID,
		idleTimeout: idleTimeout,
		notifier:    notifier,
		active:      make(map[string]tree.PID),
		snapshots:   make(map[string]*pb_room.RoomSnapshot),
		codeIndex:   make(map[string]string),
	}
}

// CanAcceptNew 报告所属玩法管理器当前是否允许创建新房间。
func (r *Registry) CanAcceptNew() bool {
	return r.drain.CanAcceptNew()
}

// ActiveCount 返回当前玩法存活的房间实例数量。
func (r *Registry) ActiveCount() int {
	return len(r.active)
}

// HandleEvent 统一处理所属玩法管理器的开服就绪与停服摘流事件。
func (r *Registry) HandleEvent(ctx tree.Context, msg *sspb.Event) {
	if gameevent.IsServerOpened(msg) {
		r.drain.MarkOpened()
		if tlog.Log != nil {
			tlog.Log.Info("[cross/%s] 玩法房间注册表已就绪", r.playKey)
		}
		ctx.Response(nil, nil)
		return
	}
	if gameevent.IsServerClosing(msg) {
		if tlog.Log != nil {
			tlog.Log.Info("[cross/%s] 进入停服摘流, activeRooms=%d", r.playKey, len(r.active))
		}
		r.drain.BeginDrain(ctx, len(r.active))
		return
	}
	ctx.Response(nil, fmt.Errorf("cross %s: unsupported event %q", r.playKey, msg.GetName()))
}

// allocateRoomCode 在当前注册表内分配一个未占用的 6 位数字短房间码。
func (r *Registry) allocateRoomCode() string {
	var buf [4]byte
	for attempt := 0; attempt < 64; attempt++ {
		var num uint32
		if _, err := rand.Read(buf[:]); err == nil {
			num = binary.LittleEndian.Uint32(buf[:])
		} else {
			num = uint32(time.Now().UnixNano()) + uint32(attempt*7919)
		}
		code := fmt.Sprintf("%06d", 100000+(num%900000))
		if _, exists := r.codeIndex[code]; !exists {
			return code
		}
	}
	return fmt.Sprintf("%06d", 100000+(uint32(len(r.codeIndex)+1)%900000))
}

// Spawn 生成带节点路由的房间编号并启动挂载了具体玩法逻辑的底层 RoomActor（支持单人直开或多人组队）。
func (r *Registry) Spawn(managerPID tree.PID, spec SpawnSpec) (*pb_room.RoomSnapshot, pb_common.ErrCode) {
	if !r.drain.CanAcceptNew() {
		return nil, pb_common.ErrCode_CROSS_UNAVAILABLE
	}
	if r.serverID <= 0 || r.nodeID <= 0 || spec.StageID == "" || spec.Gameplay == nil {
		return nil, pb_common.ErrCode_INVALID_CROSS_REQUEST
	}
	ep, ok := kit.EndpointFromProto(spec.Creator.GetEndpoint())
	if !ok || spec.Creator.GetRole() == nil {
		return nil, pb_common.ErrCode_INVALID_CROSS_REQUEST
	}
	playKey := spec.PlayKey
	if playKey == "" {
		playKey = r.playKey
	}
	mode := spec.Mode
	autoStart := spec.AutoStart
	maxMembers := spec.MaxMembers
	publicRecruit := spec.PublicRecruit
	switch mode {
	case pb_room.RoomMode_ROOM_MODE_SOLO:
		maxMembers = 1
		autoStart = true
		publicRecruit = false
	case pb_room.RoomMode_ROOM_MODE_TEAM:
		// 保持调用方指定的 maxMembers（0 时由 RoomActor 采用默认值）、autoStart 与 publicRecruit。
	default:
		return nil, pb_common.ErrCode_INVALID_CROSS_REQUEST
	}

	roomID := def.CrossRoomID(r.serverID, r.nodeID, uuid.NewString())
	roomCode := ""
	if mode == pb_room.RoomMode_ROOM_MODE_TEAM {
		roomCode = r.allocateRoomCode()
	}
	params := actor.Params{
		RoomID:        roomID,
		RoomCode:      roomCode,
		PlayKey:       playKey,
		StageID:       spec.StageID,
		Mode:          mode,
		MaxMembers:    maxMembers,
		AutoStart:     autoStart,
		PublicRecruit: publicRecruit,
		Creator:       spec.Creator,
		Gameplay:      spec.Gameplay,
		ManagerPID:    managerPID,
		Notifier:      r.notifier,
		IdleTimeout:   r.idleTimeout,
	}
	pid := tree.SpawnOne(actor.NewRoomActor(params))
	snap := actor.InitialSnapshot(params)
	r.active[roomID] = pid
	r.snapshots[roomID] = proto.Clone(snap).(*pb_room.RoomSnapshot)
	if roomCode != "" {
		r.codeIndex[roomCode] = roomID
	}
	if tlog.Log != nil {
		tlog.Log.Info("[cross/%s] 创建玩法房间, roomID=%v code=%v stageID=%v mode=%v autoStart=%v leader=%v originServer=%v",
			playKey, roomID, roomCode, spec.StageID, mode, autoStart, ep.UID, ep.Source.ServerID)
	}
	return snap, pb_common.ErrCode_OK
}

// LookupByCode 按 6 位短房间码查找当前节点存活的房间编号与 Actor 地址。
func (r *Registry) LookupByCode(roomCode string) (string, tree.PID, bool) {
	if roomCode == "" {
		return "", tree.PID{}, false
	}
	roomID, ok := r.codeIndex[roomCode]
	if !ok {
		return "", tree.PID{}, false
	}
	pid, alive := r.active[roomID]
	if !alive {
		return "", tree.PID{}, false
	}
	return roomID, pid, true
}

// ListPublicWaiting 返回指定关卡当前处于准备阶段、未满员且开启了公开招募的房间快照列表。
func (r *Registry) ListPublicWaiting(stageID string, originServerID uint32, singleServerOnly bool) []*pb_room.RoomSnapshot {
	var list []*pb_room.RoomSnapshot
	for roomID, snap := range r.snapshots {
		if _, alive := r.active[roomID]; !alive || snap == nil {
			continue
		}
		if snap.GetMode() != pb_room.RoomMode_ROOM_MODE_TEAM ||
			snap.GetPhase() != pb_room.RoomPhase_ROOM_PHASE_WAITING ||
			!snap.GetPublicRecruit() {
			continue
		}
		if uint32(len(snap.GetMembers())) >= snap.GetMaxMembers() {
			continue
		}
		if stageID != "" && snap.GetStageId() != stageID {
			continue
		}
		if singleServerOnly && originServerID > 0 && len(snap.GetMembers()) > 0 &&
			snap.GetMembers()[0].GetOriginServerId() != originServerID {
			continue
		}
		list = append(list, proto.Clone(snap).(*pb_room.RoomSnapshot))
	}
	sort.Slice(list, func(i, j int) bool {
		return list[i].GetRoomCode() < list[j].GetRoomCode()
	})
	return list
}

// OnSnapshotChanged 更新存活房间的最新快照缓存。
func (r *Registry) OnSnapshotChanged(msg *actor.SnapshotChanged) {
	if msg == nil || msg.RoomID == "" || msg.Snapshot == nil {
		return
	}
	if _, alive := r.active[msg.RoomID]; alive {
		r.snapshots[msg.RoomID] = proto.Clone(msg.Snapshot).(*pb_room.RoomSnapshot)
	}
}

// OnStopped 清理已结束的房间实例登记、短房间码与快照缓存，并在摘流期推进关服应答。
func (r *Registry) OnStopped(msg *actor.ActorStopped) {
	if msg == nil || msg.RoomID == "" {
		return
	}
	if pid, exists := r.active[msg.RoomID]; exists && pid == msg.PID {
		if snap := r.snapshots[msg.RoomID]; snap != nil && snap.GetRoomCode() != "" {
			delete(r.codeIndex, snap.GetRoomCode())
		}
		delete(r.snapshots, msg.RoomID)
		delete(r.active, msg.RoomID)
		if tlog.Log != nil {
			tlog.Log.Info("[cross/%s] 回收玩法房间, roomID=%v remaining=%d", r.playKey, msg.RoomID, len(r.active))
		}
		r.drain.OnActiveChanged(len(r.active))
	}
}
