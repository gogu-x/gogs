package internal

import (
	"github.com/gogu-x/gogs/battle/battle/internal/trigger/event"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
	"github.com/gogu-x/gogs/pb/sspb"
	"github.com/gogu-x/tree/tlog"
)

// towerDropEquipID 是爬塔试炼中可拾取的缚灵护腕配置编号。
const towerDropEquipID = 4

// towerDropGrantID 标识每场每个参战单位仅能领取一次的装备。
const towerDropGrantID = "tower-hp-drop"

// trackTowerDrop 按每次扣血后的血量判断掉落资格，后续回血不撤销本次资格。
func (live *liveBattle) trackTowerDrop(ctx event.Context) {
	// 只有防守方怪物受到伤害时才检查掉落。
	if ctx.Target.Team != pb.BattleTeam_BATTLE_TEAM_DEFENDER {
		return
	}
	// 血量恰好降到四分之三时也能领取，先除后乘避免溢出。
	maxHP := ctx.TargetMaxHP
	if ctx.TargetHP > (maxHP/4)*3+(maxHP%4)*3/4 {
		return
	}
	live.dropCandidates = append(live.dropCandidates, ctx.Source.ID)
}

// offerTowerDrop 在整批效果结算后登记掉落，本批已经结束战斗时跳过。
func (a *BattleActor) offerTowerDrop(candidates []string) {
	b := a.p.Battle
	if b == nil || b.InputDone() {
		return
	}
	for _, actorID := range candidates {
		for _, owner := range a.members {
			if !owner.owns(actorID) {
				continue
			}
			if b.ReceivedGrant(actorID, towerDropGrantID) != nil {
				continue
			}
			pending := false
			for _, offer := range a.offers[actorID] {
				if offer.GetGrantId() == towerDropGrantID {
					pending = true
					break
				}
			}
			if pending {
				continue
			}
			req := &sspb.ApplyBattleGrantReq{Uid: owner.UID, BattleId: b.ID(), UnitId: actorID, RequirePickup: true,
				Grant: &pb.BattleGrant{GrantId: towerDropGrantID, Effect: &pb.BattleGrant_EquipConfigId{EquipConfigId: towerDropEquipID}}}
			if err := a.issueGrant(owner, req); err != nil && tlog.Log != nil {
				tlog.Log.Warn("[战斗/offerTowerDrop] 登记装备掉落失败, battle=%v unit=%v pid=%v err=%v", b.ID(), actorID, owner.UID, err)
			}
		}
	}
}
