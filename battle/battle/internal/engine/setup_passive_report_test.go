package engine

import (
	"github.com/gogu-x/gogs/battle/battle/internal/skill"
	"github.com/gogu-x/gogs/glconf"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
	"slices"
	"testing"
)

// TestPassiveReport 验证两轮双核联动的来源和提示顺序，群攻、多段效果只提示一次。
func TestPassiveReport(t *testing.T) {
	installPassiveEffects(t)
	b := newPassiveEffectBattle(t, 1001, 1002, 1003, 1004, 1005, 1006, 1007, 1008, 1009, 1010, 1011, 1012)
	for _, at := range []int64{0, 100, 200, 300, 400} {
		var sources, prompts []int32
		for _, e := range eventAction(t, b, at, "hero", "basic") {
			if e.GetPassiveId() != 0 {
				sources = append(sources, e.GetPassiveId())
			}
			prompts = append(prompts, e.GetTriggeredPassiveIds()...)
		}
		if at != 200 && at != 400 {
			if len(sources) != 0 || len(prompts) != 0 {
				t.Fatalf("普通攻击带出了被动来源或提示 %v %v", sources, prompts)
			}
			continue
		}
		// 玄冰甲治疗与增防同源，劫霜鸣的两次群体伤害和两次眩晕同源。
		wantSources := []int32{
			1001, 1001, 1003, 1003, 1005, 1006, 1006,
			1002, 1002, 1007, 1008, 1008, 1010, 1012, 1012, 1012, 1012,
		}
		wantPrompts := []int32{1001, 1011, 1003, 1005, 1006, 1002, 1011, 1007, 1008, 1010, 1012}
		if at == 400 {
			// 第二轮两个目标均符合碎冰和九霄劫，霜雷引仍由两个核心分别提示。
			wantPrompts = []int32{1001, 1004, 1011, 1003, 1005, 1006, 1002, 1009, 1011, 1007, 1008, 1010, 1012}
		}
		if !slices.Equal(sources, wantSources) || !slices.Equal(prompts, wantPrompts) {
			t.Fatalf("%d 毫秒来源 %v，提示 %v", at, sources, prompts)
		}
	}
}

// TestPassiveReportPartialTargets 验证碎冰只提示在实际受强化的后排，缺少天雷时不提示霜雷引。
func TestPassiveReportPartialTargets(t *testing.T) {
	installPassiveEffects(t)
	b := newPassiveEffectBattle(t, 1001, 1004, 1011)
	grant := &pb.BattleGrant{GrantId: "slow", Effect: &pb.BattleGrant_StatusConfigId{StatusConfigId: 10}}
	slow := &StatusConfig{ID: "10", Kind: pb.StatusType_STATUS_TYPE_ATTRIBUTE_MODIFIER,
		DurationMS: 2000, Modifier: AttributeModifier{SpeedFlat: -12}}
	if err := b.ApplyGrant("back", grant, nil, slow); err != nil {
		t.Fatal(err)
	}
	eventAction(t, b, 0, "hero", "basic")
	eventAction(t, b, 100, "hero", "basic")
	var hits []*pb.BattleEvent
	for _, e := range eventAction(t, b, 200, "hero", "basic") {
		if e.GetPassiveId() == 1001 {
			hits = append(hits, e)
		}
	}
	if len(hits) != 2 || hits[0].GetTargetId() != "front" || hits[0].GetAmount() != 150 ||
		!slices.Equal(hits[0].GetTriggeredPassiveIds(), []int32{1001}) ||
		hits[1].GetTargetId() != "back" || hits[1].GetAmount() != 230 ||
		!slices.Equal(hits[1].GetTriggeredPassiveIds(), []int32{1004}) {
		t.Fatal(hits)
	}
}

// TestPassiveStatusReport 验证被动施加、刷新和周期效果均保留来源，周期和移除不重复提示。
func TestPassiveStatusReport(t *testing.T) {
	for _, kind := range []pb.StatusType{pb.StatusType_STATUS_TYPE_DOT, pb.StatusType_STATUS_TYPE_HOT} {
		t.Run(kind.String(), func(t *testing.T) {
			setup := eventPassiveSetup(t, eventSkill{
				Event: skill.EventAfterAttack, Relation: skill.RelationSelf,
				Effects: []glconf.BattleSkillEffectCfg{
					{EffectType: int32(skill.EffectStatus), StatusID: 10, TargetRule: eventFoe, StatusTargetRule: eventFoe},
				},
			})
			setup.Units[0].Skills.Triggered()[0].Triggers[0].Steps[0].Status = &StatusConfig{
				ID: "pulse", Kind: kind, DurationMS: 400, IntervalMS: 200, Potency: 10,
			}
			b := startEventBattle(t, setup)
			var reports []*pb.BattleEvent
			for _, at := range []int64{0, 100} {
				for _, e := range eventAction(t, b, at, "hero", "basic") {
					if e.GetStatusId() == "pulse" {
						reports = append(reports, e)
					}
				}
			}
			reports = append(reports, b.AdvanceClock(500)...)
			if len(reports) != 4 || reports[2].GetAmount() != 10 || reports[3].GetType() != pb.BattleEventType_BATTLE_EVENT_TYPE_STATUS_REMOVED {
				t.Fatal(reports)
			}
			for i, e := range reports {
				var want []int32
				if i < 2 {
					want = []int32{eventSkillID}
				}
				if e.GetPassiveId() != eventSkillID || e.GetStatusVersion() != uint64(min(i+1, 2)) ||
					!slices.Equal(e.GetTriggeredPassiveIds(), want) {
					t.Fatalf("状态战报来源或提示异常 %v", e)
				}
			}
		})
	}
}
