package ladder

import (
	"sort"

	"github.com/gogu-x/gogs/conf"
	"github.com/gogu-x/gogs/def"
	"github.com/gogu-x/gogs/game/battle"
	"github.com/gogu-x/gogs/game/cross"
	"github.com/gogu-x/gogs/game/play/internal/logic/assets"
	"github.com/gogu-x/gogs/game/play/internal/logic/combat"
	"github.com/gogu-x/gogs/game/play/internal/logic/room"
	"github.com/gogu-x/gogs/game/play/internal/player"
	"github.com/gogu-x/gogs/glconf"
	"github.com/gogu-x/gogs/pb/cspb/pb_battle"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
	"github.com/gogu-x/gogs/pb/cspb/pb_ladder"
	"github.com/gogu-x/gogs/pb/sspb"
)

// NormalizeMode 规范化客户端传入的天梯模式（未指定时默认 1v1）。
func NormalizeMode(mode pb_ladder.LadderMode) (pb_ladder.LadderMode, bool) {
	if mode == pb_ladder.LadderMode_LADDER_MODE_UNSPECIFIED {
		return pb_ladder.LadderMode_LADDER_MODE_1V1, true
	}
	switch mode {
	case pb_ladder.LadderMode_LADDER_MODE_1V1,
		pb_ladder.LadderMode_LADDER_MODE_3V3,
		pb_ladder.LadderMode_LADDER_MODE_5V5:
		return mode, true
	default:
		return pb_ladder.LadderMode_LADDER_MODE_UNSPECIFIED, false
	}
}

// currentRealmID 获取玩家当前修炼境界编号，尚未初始化修炼存档时默认返回 1。
func currentRealmID(p *player.Player) int32 {
	if p == nil {
		return 1
	}
	if m := p.GetCultivationMgr(); m != nil && m.GetRealmID() > 0 {
		return m.GetRealmID()
	}
	return 1
}

// ResolveBracketID 按修炼境界查找对应的大境界赛区编号。
func ResolveBracketID(realmID int32) int32 {
	rows := glconf.GetAllLadderBracketCfg()
	if len(rows) == 0 {
		return 1
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Sort < rows[j].Sort })
	for _, b := range rows {
		if realmID >= b.MinRealmID && realmID <= b.MaxRealmID {
			return b.CfgID
		}
	}
	if realmID > rows[len(rows)-1].MaxRealmID {
		return rows[len(rows)-1].CfgID
	}
	return rows[0].CfgID
}

// ShouldSyncBreakthrough 判断突破前后境界是否跨越了天梯大境界赛区。
func ShouldSyncBreakthrough(beforeRealmID, afterRealmID int32) bool {
	if beforeRealmID <= 0 || afterRealmID <= 0 || beforeRealmID == afterRealmID {
		return false
	}
	return ResolveBracketID(beforeRealmID) != ResolveBracketID(afterRealmID)
}

// BuildProfile 从本服玩家存档组装权威天梯档案；requireRole 为真时同步编译战斗角色快照。
func BuildProfile(p *player.Player, requireRole bool) (*sspb.CrossLadderProfile, pb_common.ErrCode) {
	if p == nil || p.GetUID() == 0 {
		return nil, pb_common.ErrCode_INVALID_LADDER_REQUEST
	}
	var role *pb_battle.Role
	if requireRole {
		var code pb_common.ErrCode
		role, code = combat.BuildRole(p)
		if code != pb_common.ErrCode_OK {
			return nil, code
		}
	}
	return &sspb.CrossLadderProfile{
		Endpoint:     room.BuildEndpoint(p.GetUID()),
		Name:         p.Name,
		AppearanceId: 0,
		RealmId:      currentRealmID(p),
		Role:         role,
	}, pb_common.ErrCode_OK
}

// BuildGetInfoCall 构造查询个人天梯面板信息的跨服主节点请求。
func BuildGetInfoCall(p *player.Player, req *pb_ladder.GetLadderInfoReq) (*cross.CallPrimaryService, pb_common.ErrCode) {
	mode, ok := NormalizeMode(req.GetMode())
	if !ok {
		return nil, pb_common.ErrCode_INVALID_LADDER_REQUEST
	}
	profile, code := BuildProfile(p, false)
	if code != pb_common.ErrCode_OK {
		return nil, code
	}
	return &cross.CallPrimaryService{
		ServiceName: def.CrossLadder,
		Message: &sspb.CrossGetLadderInfoReq{
			Mode:    mode,
			Profile: profile,
		},
	}, pb_common.ErrCode_OK
}

// BuildGetRankCall 构造查询指定大境界赛区排行榜的跨服主节点请求。
func BuildGetRankCall(uid uint64, req *pb_ladder.GetLadderRankReq) (*cross.CallPrimaryService, pb_common.ErrCode) {
	if uid == 0 {
		return nil, pb_common.ErrCode_INVALID_LADDER_REQUEST
	}
	mode, ok := NormalizeMode(req.GetMode())
	if !ok {
		return nil, pb_common.ErrCode_INVALID_LADDER_REQUEST
	}
	return &cross.CallPrimaryService{
		ServiceName: def.CrossLadder,
		Message: &sspb.CrossGetLadderRankReq{
			Mode:           mode,
			BracketId:      req.GetBracketId(),
			Uid:            uid,
			OriginServerId: uint32(conf.ServerID),
		},
	}, pb_common.ErrCode_OK
}

// BuildBattleReadyCall 构造客户端完成战斗加载页后上报跨服天梯已就绪的请求。
func BuildBattleReadyCall(uid uint64, matchID string) (*cross.CallPrimaryService, pb_common.ErrCode) {
	if uid == 0 || matchID == "" {
		return nil, pb_common.ErrCode_INVALID_BATTLE_REQUEST
	}
	return &cross.CallPrimaryService{
		ServiceName: def.CrossLadder,
		Message: &sspb.CrossLadderBattleReadyReq{
			MatchId:  matchID,
			Operator: room.BuildEndpoint(uid),
		},
	}, pb_common.ErrCode_OK
}

// BuildGetHistoryCall 构造查询近期交锋录的跨服主节点请求。
func BuildGetHistoryCall(uid uint64, req *pb_ladder.GetLadderHistoryReq) (*cross.CallPrimaryService, pb_common.ErrCode) {
	if uid == 0 {
		return nil, pb_common.ErrCode_INVALID_LADDER_REQUEST
	}
	mode, ok := NormalizeMode(req.GetMode())
	if !ok {
		return nil, pb_common.ErrCode_INVALID_LADDER_REQUEST
	}
	return &cross.CallPrimaryService{
		ServiceName: def.CrossLadder,
		Message: &sspb.CrossGetLadderHistoryReq{
			Mode: mode,
			Uid:  uid,
		},
	}, pb_common.ErrCode_OK
}

// BuildClaimTierCall 构造向跨服主节点校验并标记段位首达奖励领取的请求。
func BuildClaimTierCall(uid uint64, req *pb_ladder.ClaimLadderTierRewardReq) (*cross.CallPrimaryService, pb_common.ErrCode) {
	if uid == 0 || req == nil || req.GetTierId() <= 0 {
		return nil, pb_common.ErrCode_INVALID_LADDER_REQUEST
	}
	mode, ok := NormalizeMode(req.GetMode())
	if !ok {
		return nil, pb_common.ErrCode_INVALID_LADDER_REQUEST
	}
	if glconf.GetLadderTierCfgNoErr(req.GetTierId()) == nil {
		return nil, pb_common.ErrCode_CONFIG_UNAVAILABLE
	}
	return &cross.CallPrimaryService{
		ServiceName: def.CrossLadder,
		Message: &sspb.CrossClaimLadderTierReq{
			Mode:     mode,
			TierId:   req.GetTierId(),
			Operator: room.BuildEndpoint(uid),
		},
	}, pb_common.ErrCode_OK
}

// GrantTierRewards 按 LadderTierCfg 配置将段位首达奖励发放到玩家背包/资产。
func GrantTierRewards(p *player.Player, tierID int32) pb_common.ErrCode {
	if p == nil || tierID <= 0 {
		return pb_common.ErrCode_PARAM
	}
	tier := glconf.GetLadderTierCfgNoErr(tierID)
	if tier == nil {
		return pb_common.ErrCode_CONFIG_UNAVAILABLE
	}
	for _, reward := range tier.Rewards {
		if reward == nil || reward.GetId() <= 0 || reward.GetCount() <= 0 {
			continue
		}
		item := glconf.GetItemCfgNoErr(reward.GetId())
		if item == nil {
			return pb_common.ErrCode_CONFIG_UNAVAILABLE
		}
		if code := assets.AddItemByConfig(p, item, reward.GetCount()); code != pb_common.ErrCode_OK {
			return code
		}
	}
	return pb_common.ErrCode_OK
}

// BuildStartMatchCall 校验解锁境界并组装权威角色快照，投递单排天梯匹配票据。
func BuildStartMatchCall(p *player.Player, req *pb_ladder.StartLadderMatchReq) (*cross.CallPrimaryService, pb_common.ErrCode) {
	mode, ok := NormalizeMode(req.GetMode())
	if !ok {
		return nil, pb_common.ErrCode_INVALID_LADDER_REQUEST
	}
	unlockRealm := int32(1)
	if rule := glconf.GetLadderRuleCfgNoErr(1); rule != nil && rule.UnlockRealmID > 0 {
		unlockRealm = rule.UnlockRealmID
	}
	if currentRealmID(p) < unlockRealm {
		return nil, pb_common.ErrCode_LADDER_LOCKED
	}
	profile, code := BuildProfile(p, true)
	if code != pb_common.ErrCode_OK {
		return nil, code
	}
	return &cross.CallPrimaryService{
		ServiceName: def.CrossLadder,
		Message: &sspb.CrossJoinLadderMatchReq{
			Mode:    mode,
			Members: []*sspb.CrossLadderProfile{profile},
		},
	}, pb_common.ErrCode_OK
}

// BuildCancelMatchCall 构造取消天梯匹配的跨服请求。
func BuildCancelMatchCall(uid uint64, mode pb_ladder.LadderMode, reason pb_ladder.LadderCancelReason) (*cross.CallPrimaryService, pb_common.ErrCode) {
	if uid == 0 {
		return nil, pb_common.ErrCode_INVALID_LADDER_REQUEST
	}
	norm, ok := NormalizeMode(mode)
	if !ok {
		return nil, pb_common.ErrCode_INVALID_LADDER_REQUEST
	}
	return &cross.CallPrimaryService{
		ServiceName: def.CrossLadder,
		Message: &sspb.CrossCancelLadderMatchReq{
			Mode:     norm,
			Operator: room.BuildEndpoint(uid),
			Reason:   reason,
		},
	}, pb_common.ErrCode_OK
}

// BuildSettleBattleCall 构造天梯 PVP 战后向跨服主节点上报终局结果的幂等结算请求。
func BuildSettleBattleCall(uid uint64, settlement *battle.Settlement) (*cross.CallPrimaryService, pb_common.ErrCode) {
	if uid == 0 || settlement == nil || settlement.BattleID == "" || settlement.LadderMatchID == "" ||
		settlement.BattleType != pb_battle.BattleType_BATTLE_TYPE_PVP {
		return nil, pb_common.ErrCode_INVALID_BATTLE_REQUEST
	}
	return &cross.CallPrimaryService{
		ServiceName: def.CrossLadder,
		Message: &sspb.CrossSettleLadderMatchReq{
			MatchId:      settlement.LadderMatchID,
			BattleId:     settlement.BattleID,
			Outcome:      settlement.Outcome,
			ElapsedMs:    settlement.ElapsedMs,
			TotalActions: settlement.TotalActions,
			Operator:     room.BuildEndpoint(uid),
		},
	}, pb_common.ErrCode_OK
}

// BuildSyncRealmCall 构造境界突破后的跨服赛区迁移请求。
func BuildSyncRealmCall(p *player.Player) (*cross.CallPrimaryService, pb_common.ErrCode) {
	if p == nil || p.GetUID() == 0 {
		return nil, pb_common.ErrCode_INVALID_LADDER_REQUEST
	}
	return &cross.CallPrimaryService{
		ServiceName: def.CrossLadder,
		Message: &sspb.CrossSyncLadderRealmReq{
			Operator:     room.BuildEndpoint(p.GetUID()),
			Name:         p.Name,
			AppearanceId: 0,
			RealmId:      currentRealmID(p),
		},
	}, pb_common.ErrCode_OK
}
