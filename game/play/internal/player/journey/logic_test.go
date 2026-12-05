package journey_test

import (
	"github.com/gogu-x/gogs/game/play/internal/player"
	"github.com/gogu-x/gogs/game/play/internal/player/journey"
	"github.com/gogu-x/gogs/glconf"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_journey"
	"github.com/gogu-x/tree/tlog"
	"go.mongodb.org/mongo-driver/v2/bson"
	"testing"
	"time"
)

// TestJourney 验证服丹、突破、跨日和重复领取在同一份服务端存档上结算。
func TestJourney(t *testing.T) {
	tlog.NewLog("", 0)
	if err := glconf.SetCultivationRuleCfgForTest([]*glconf.CultivationRuleCfg{{CfgID: 1, InitialRealm: 2, OfflineSeconds: 60, CooldownMS: 350}}); err != nil {
		t.Fatal(err)
	}
	if err := glconf.SetCultivationRealmCfgForTest([]*glconf.CultivationRealmCfg{{CfgID: 2, NextID: 5, Required: 600, PerMinute: 10}, {CfgID: 5}}); err != nil {
		t.Fatal(err)
	}
	if err := glconf.SetCultivationPillCfgForTest([]*glconf.CultivationPillCfg{{CfgID: 7, Gain: 600, InitialCount: 1}}); err != nil {
		t.Fatal(err)
	}
	if err := glconf.SetJourneyTaskCfgForTest([]*glconf.JourneyTaskCfg{{CfgID: 20, Category: 1, Goal: "visit", Target: 1, PillID: 7, RewardCount: 2}, {CfgID: 21, Category: 2, Goal: "breakthroughs", Target: 1, PillID: 7, RewardCount: 1}}); err != nil {
		t.Fatal(err)
	}
	owner := &player.Player{UID: 42}
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	var revision uint64
	send := func(action pb.JourneyAction, target int32) *pb.JourneyAck {
		now = now.Add(time.Second)
		return journey.Apply(owner, &pb.JourneyReq{RequestId: 1, Action: action, Target: target, ExpectedRevision: revision}, now)
	}
	state := send(pb.JourneyAction_JOURNEY_QUERY, 0)
	if state.GetRealmId() != 2 || state.GetPills()[7] != 1 {
		t.Fatal(state)
	}
	revision = state.GetRevision()
	state = send(pb.JourneyAction_JOURNEY_CLAIM_TASK, 20)
	if state.GetCode() != pb_common.ErrCode_ACTV_REWARD_NOT_READY {
		t.Fatal(state)
	}
	now = now.Add(12 * time.Hour)
	state = send(pb.JourneyAction_JOURNEY_VISIT_CULTIVATION, 0)
	if state.GetProgress() > 11 || state.GetProgress() < 10 {
		t.Fatal("离线收益未封顶", state)
	}
	revision = state.GetRevision()
	state = send(pb.JourneyAction_JOURNEY_CLAIM_TASK, 20)
	if state.GetCode() != 0 || state.GetPills()[7] != 3 {
		t.Fatal(state)
	}
	next := state.GetRevision()
	state = send(pb.JourneyAction_JOURNEY_CLAIM_TASK, 20)
	if state.GetCode() != pb_common.ErrCode_STALE_REVISION || state.GetPills()[7] != 3 {
		t.Fatal(state)
	}
	revision = next
	state = send(pb.JourneyAction_JOURNEY_CLAIM_TASK, 20)
	if state.GetCode() != pb_common.ErrCode_ACTV_REWARD_ALREADY_CLAIMED {
		t.Fatal(state)
	}
	state = send(pb.JourneyAction_JOURNEY_USE_PILL, 7)
	if state.GetCode() != 0 || state.GetProgress() != 600 || state.GetPills()[7] != 2 {
		t.Fatal(state)
	}
	revision = state.GetRevision()
	state = send(pb.JourneyAction_JOURNEY_BREAKTHROUGH, 0)
	if state.GetRealmId() != 5 || state.GetProgress() != 0 {
		t.Fatal(state)
	}
	revision = state.GetRevision()
	state = send(pb.JourneyAction_JOURNEY_CLAIM_TASK, 21)
	if state.GetCode() != 0 || state.GetPills()[7] != 3 {
		t.Fatal(state)
	}
	saved := owner.DeepCopy()
	encoded, err := bson.Marshal(saved)
	if err != nil {
		t.Fatal(err)
	}
	var restored player.Player
	if err := bson.Unmarshal(encoded, &restored); err != nil {
		t.Fatal(err)
	}
	if restored.GetJourney().GetVersion() != revision+1 || restored.GetJourney().GetPills()[7] != 3 {
		t.Fatal("修炼存档未保留版本或丹药库存")
	}
	owner = &restored
	now = now.Add(24 * time.Hour)
	state = send(pb.JourneyAction_JOURNEY_VISIT_CULTIVATION, 0)
	revision = state.GetRevision()
	state = send(pb.JourneyAction_JOURNEY_CLAIM_TASK, 20)
	if state.GetCode() != 0 || state.GetPills()[7] != 5 || saved.GetJourney().GetPills()[7] != 3 {
		t.Fatal(state)
	}
	revision = state.GetRevision()
	state = send(pb.JourneyAction_JOURNEY_CLAIM_TASK, 21)
	if state.GetCode() != pb_common.ErrCode_ACTV_REWARD_ALREADY_CLAIMED {
		t.Fatal(state)
	}
}
