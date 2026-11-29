package internal

import (
	"testing"
	"time"

	"github.com/gogu-x/gogs/battle/battle"
	"github.com/gogu-x/gogs/glconf"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
	common "github.com/gogu-x/gogs/pb/cspb/pb_common"
	"github.com/gogu-x/tree"
	"google.golang.org/protobuf/proto"
)

// TestPlayerStunDoesNotPauseEnemyRobots 验证真实限时眩晕只跳过玩家行动，两个敌方机器人独立持续出手。
func TestPlayerStunDoesNotPauseEnemyRobots(t *testing.T) {
	MainTest(t)
	const stunDurationMS int64 = 750
	previousStatuses := glconf.GetAllBattleStatusCfg()
	t.Cleanup(func() {
		if err := glconf.SetBattleStatusConfigsForTest(previousStatuses); err != nil {
			t.Errorf("恢复状态配置失败: %v", err)
		}
	})
	if err := glconf.SetBattleStatusConfigsForTest([]*glconf.BattleStatusCfg{{
		CfgID: 91, Kind: int32(pb.StatusType_STATUS_TYPE_STUN), DurationMS: stunDurationMS,
	}}); err != nil {
		t.Fatal(err)
	}
	if err := glconf.SetBattleConfigsForTest(
		[]*glconf.BattleRoleCfg{{CfgID: 1, MaxHP: 10000, Attack: 20, Defense: 5, Speed: 10, DefaultPosition: 1, BasicSkillID: 1, InitialStatusIDs: []int32{91}}},
		[]*glconf.BattleSkillCfg{{CfgID: 1, TargetRule: int32(pb.TargetRule_TARGET_RULE_ENEMY_SINGLE), Effects: []*common.TypIDVal{{Typ: "battle_damage", Pro: 1000}}}},
		nil,
		[]*glconf.BattleMonsterCfg{
			{CfgID: 1, MaxHP: 10000, Attack: 10, Defense: 2, Speed: 10, BasicSkillID: 1, AIFirstDelayMS: 25, AISkillSequence: []int32{1}},
			{CfgID: 2, MaxHP: 10000, Attack: 10, Defense: 2, Speed: 10, BasicSkillID: 1, AIFirstDelayMS: 40, AICastRules: []*common.TypIDVal{{Typ: "always", Id: 1}}},
		},
		[]*glconf.BattleMonsterGroupCfg{{CfgID: 1, Members: []*common.TypIDVal{{Typ: "battle_monster", Id: 1, Val: 1}, {Typ: "battle_monster", Id: 2, Val: 2}}}},
		[]*glconf.BattleRuleCfg{{BattleType: int32(pb.BattleType_BATTLE_TYPE_TOWER), ATBThreshold: 500, MaxDurationMS: 5000, CritMultiplierPermille: 1500}},
	); err != nil {
		t.Fatal(err)
	}

	server := New()
	events := make(chan proto.Message, 512)
	server.notifier = battle.NotifyFunc(func(_ battle.Source, message proto.Message) error {
		events <- message
		return nil
	})
	manager := spawnTestServer(t, server, &observedServer{Server: server})
	value, err := tree.Request(manager, &pb.StartBattleReq{
		UID: 7, ServerID: 1, SourceNodeId: 2, BattleType: pb.BattleType_BATTLE_TYPE_TOWER,
		AttackerRoles: []*pb.Role{{RoleId: "player", RoleConfigId: 1}}, MonsterGroupConfigId: 1,
	}).AwaitTimeout(time.Second)
	if err != nil {
		t.Fatal(err)
	}
	battleID := value.(*pb.StartBattleAck).GetBattleId()
	value, err = tree.Request(manager, &activeBattleQuery{battleID: battleID}).AwaitTimeout(time.Second)
	if err != nil {
		t.Fatal(err)
	}
	actor := value.(tree.PID)
	enemyHits := make(map[string]int)
	var expireMS int64
	var stunInstance, skippedAction uint64
	var skippedAccepted, expired, resumed, resumeAccepted bool
	deadline := time.NewTimer(3 * time.Second)
	defer deadline.Stop()
	for {
		select {
		case <-deadline.C:
			t.Fatalf("眩晕隔离验证超时: skipped=%d accepted=%v expired=%v resumed=%v hits=%v", skippedAction, skippedAccepted, expired, resumed, enemyHits)
		case message := <-events:
			switch notification := message.(type) {
			case *pb.BattleCreatedNtf:
				for _, unit := range notification.GetUnits() {
					if unit.GetTeam() == pb.BattleTeam_BATTLE_TEAM_DEFENDER {
						enemyHits[unit.GetInstanceId()] = 0
					}
				}
				if len(enemyHits) != 2 {
					t.Fatalf("应创建两个独立敌方单位: %v", notification.GetUnits())
				}
			case *pb.BattleInputAck:
				if notification.GetCode() != common.ErrCode_OK {
					t.Fatalf("玩家输入未进入行动结算: %v", notification)
				}
				if notification.GetSequence() == 1 {
					if notification.GetCurrentMs() >= expireMS || notification.GetAction() != skippedAction {
						t.Fatalf("第一条输入没有在眩晕期间被跳过: %v skipped=%d", notification, skippedAction)
					}
					skippedAccepted = true
				} else if notification.GetSequence() == 2 {
					resumeAccepted = true
				}
			case *pb.BattleActionNtf:
				event := notification.GetEvent()
				switch event.GetType() {
				case pb.BattleEventType_BATTLE_EVENT_TYPE_STATUS_APPLIED:
					if event.GetTargetId() != "player" || event.GetStatusId() != "91" {
						continue
					}
					expireMS, stunInstance = event.GetStatusExpireMs(), event.GetStatusInstanceId()
					if event.GetStatusType() != pb.StatusType_STATUS_TYPE_STUN || expireMS != stunDurationMS || stunInstance == 0 {
						t.Fatalf("开场未施加真实限时眩晕: %v", event)
					}
					if !tree.Send(actor, &pb.BattleInputReq{UID: 7, BattleId: battleID, UnitId: "player", SkillId: "1", Sequence: 1}) {
						t.Fatal("眩晕期间玩家输入投递失败")
					}
				case pb.BattleEventType_BATTLE_EVENT_TYPE_ACTION_SKIPPED:
					if event.GetActorId() != "player" || event.GetElapsedMs() >= expireMS {
						t.Fatalf("眩晕错误跳过了其他单位或到期后的行动: %v", event)
					}
					skippedAction = event.GetAction()
				case pb.BattleEventType_BATTLE_EVENT_TYPE_SKILL_USED:
					if event.GetActorId() == "player" && event.GetElapsedMs() < expireMS {
						t.Fatalf("眩晕期间玩家仍然释放了技能: %v", event)
					}
				case pb.BattleEventType_BATTLE_EVENT_TYPE_DAMAGE:
					if event.GetActorId() == "player" {
						if !expired || event.GetElapsedMs() < expireMS {
							t.Fatalf("眩晕期间玩家仍然造成伤害: %v", event)
						}
						resumed = true
					} else if event.GetTargetId() == "player" && event.GetElapsedMs() < expireMS && skippedAction != 0 {
						if _, known := enemyHits[event.GetActorId()]; !known || event.GetHpAfter() >= event.GetHpBefore() {
							t.Fatalf("敌方伤害来源或血量变化异常: %v", event)
						}
						enemyHits[event.GetActorId()]++
					}
				case pb.BattleEventType_BATTLE_EVENT_TYPE_STATUS_REMOVED:
					if event.GetTargetId() != "player" || event.GetStatusInstanceId() != stunInstance {
						continue
					}
					if event.GetStatusType() != pb.StatusType_STATUS_TYPE_STUN || event.GetElapsedMs() != expireMS || !skippedAccepted {
						t.Fatalf("眩晕未在配置时间自然到期: %v", event)
					}
					for id, hits := range enemyHits {
						if hits < 2 {
							t.Fatalf("玩家眩晕期间敌方 %s 没有持续攻击: hits=%d all=%v", id, hits, enemyHits)
						}
					}
					expired = true
					// 第一条玩家输入之后一直等待通知，状态到期和敌方攻击均须独立推进。
					if !tree.Send(actor, &pb.BattleInputReq{UID: 7, BattleId: battleID, UnitId: "player", SkillId: "1", Sequence: 2}) {
						t.Fatal("眩晕到期后的玩家输入投递失败")
					}
				}
			case *pb.BattleAdmissionFailedNtf, *pb.BattleFinishedNtf:
				t.Fatalf("验证完成前战斗已失败或结束: %v", notification)
			}
			if expired && resumed && resumeAccepted {
				return
			}
		}
	}
}
