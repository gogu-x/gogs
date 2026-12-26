package internal

import (
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"time"

	"github.com/gogu-x/gogs/battle/battle"
	"github.com/gogu-x/gogs/conf"
	"github.com/gogu-x/gogs/def"
	"github.com/gogu-x/gogs/pb/cspb/pb_battle"
	common "github.com/gogu-x/gogs/pb/cspb/pb_common"
	"github.com/gogu-x/tree"
	"github.com/gogu-x/tree/tlog"
	"github.com/google/uuid"
)

// initRouter 注册战斗管理服务接收的消息及其处理方法。
func (s *Server) initRouter() {
	tree.RegisterFunc(&s.router, (*pb_battle.StartBattleReq)(nil), s.OnCreateBattle)
	tree.RegisterFunc(&s.router, (*battle.ActorStopped)(nil), s.OnActorStopped)

	s.router.SetFallback(func(ctx tree.Context, msg interface{}) {
		ctx.Response(nil, fmt.Errorf("battle service: unsupported message %T", msg))
	})
}

// OnCreateBattle 只校验请求包络、生成 BattleID/Seed 并创建 BattleActor。
func (s *Server) OnCreateBattle(ctx tree.Context, req *pb_battle.StartBattleReq) {
	if req == nil {
		ctx.Response(nil, fmt.Errorf("battle service: request is required"))
		return
	}
	uid := req.GetUID()
	serverID := int(req.GetServerID())
	nodeID := int(req.GetSourceNodeId())
	if (uid == 0 || serverID == 0 || nodeID == 0) &&
		req.GetBattleType() == pb_battle.BattleType_BATTLE_TYPE_PVP &&
		len(req.GetInitialMembers()) > 0 {
		for _, member := range req.GetInitialMembers() {
			if member != nil && member.GetMonsterConfigId() == 0 && member.GetUid() != 0 {
				uid = member.GetUid()
				serverID = int(member.GetServerId())
				nodeID = int(member.GetNodeId())
				break
			}
		}
	}
	if uid == 0 || serverID == 0 || nodeID == 0 {
		ctx.Response(nil, fmt.Errorf("battle service: uid, source server and source node are required"))
		return
	}
	if req.GetBattleType() == pb_battle.BattleType_BATTLE_TYPE_UNSPECIFIED {
		ctx.Response(nil, fmt.Errorf("battle service: battle type is required"))
		return
	}
	if id := req.GetJoinBattleId(); id != "" {
		if pid, ok := s.active[id]; ok && ctx.TrySend(pid, req) {
			return
		}
		source := battle.Source{ServerID: int(req.GetServerID()), NodeID: int(req.GetSourceNodeId())}
		if err := s.notifier.Notify(source, &pb_battle.BattleAdmissionFailedNtf{BattleId: id, Uid: req.GetUID(), Code: common.ErrCode_BATTLE_UNAVAILABLE}); err != nil {
			tlog.Log.Error("[战斗/入场] 入场失败通知未发送, pid=%v err=%v", req.GetUID(), err)
		}
		return
	}
	battleID := uuid.NewString()
	if req.GetAllowJoin() || req.GetBattleType() == pb_battle.BattleType_BATTLE_TYPE_PVP {
		battleID = def.BattleRoomID(conf.ServerID, conf.NodeId, battleID)
	}
	seed, err := newSeed()
	if err != nil {
		ctx.Response(nil, err)
		return
	}
	actor := battle.New(battle.Params{
		BattleID:      battleID,
		Seed:          seed,
		Request:       req,
		UID:           uid,
		Source:        battle.Source{ServerID: serverID, NodeID: nodeID},
		ManagerPID:    s.self,
		Reports:       s.reports,
		Notifier:      s.notifier,
		RetryDelay:    time.Second,
		RetryAttempts: 3,
	})
	pid := tree.SpawnOne(actor)
	s.active[battleID] = pid
	if tlog.Log != nil {
		tlog.Log.Info("[战斗/创建] 创建BattleActor, battleID=%v seed=%v uid=%v", battleID, seed, req.GetUID())
	}
	ctx.Response(&pb_battle.StartBattleAck{BattleId: battleID}, nil)
}

// OnActorStopped 清理已结束 BattleActor 的 active 登记。
func (s *Server) OnActorStopped(_ tree.Context, msg *battle.ActorStopped) {
	if msg == nil || msg.BattleID == "" {
		return
	}
	if pid, exists := s.active[msg.BattleID]; exists && pid == msg.PID {
		delete(s.active, msg.BattleID)
		if tlog.Log != nil {
			tlog.Log.Info("[战斗/回收] 清理BattleActor, battleID=%v", msg.BattleID)
		}
	}
}

// newSeed 为新战斗生成随机种子。
func newSeed() (uint64, error) {
	var bytes [8]byte
	if _, err := rand.Read(bytes[:]); err != nil {
		return 0, fmt.Errorf("battle service: generate seed: %w", err)
	}
	return binary.LittleEndian.Uint64(bytes[:]), nil
}
