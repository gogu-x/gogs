package battleconfig

import (
	"math"
	"testing"

	"github.com/gogu-x/gogs/battle/battle/internal/engine"
	"github.com/gogu-x/gogs/glconf"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
)

// leveledJadeSetup 使用正式被动表，按角色快照中每颗魂玉自己的等级编译。
func leveledJadeSetup(t *testing.T, levels map[int32]int32, ids ...int32) engine.Setup {
	t.Helper()
	setup := jadeTestSetup(t)
	role := &pb.Role{RoleId: "hero", PassiveIds: ids, PassiveLevels: levels}
	charges, synergies, err := NewDefault().buildRolePassives(role)
	if err != nil {
		t.Fatal(err)
	}
	setup.Units[0].PassiveCharges = charges
	setup.Units[0].PassiveSynergies = synergies
	return setup
}

// jadeStatusDuration 返回本批指定被动所附状态的实际持续毫秒数，未施加时为零。
func jadeStatusDuration(events []*pb.BattleEvent, id int32) int64 {
	for _, e := range events {
		if e.GetType() == pb.BattleEventType_BATTLE_EVENT_TYPE_STATUS_APPLIED && e.GetPassiveId() == id {
			return e.GetStatusExpireMs() - e.GetElapsedMs()
		}
	}
	return 0
}

// TestPassiveGrowthChecks 验证等级边界、无关被动、配置溢出和参数下标均受服务端校验。
func TestPassiveGrowthChecks(t *testing.T) {
	jadeTestSetup(t)
	for _, levels := range []map[int32]int32{{1001: -1}, {1001: 0}, {1001: 21}, {1002: 1}} {
		role := &pb.Role{PassiveIds: []int32{1001}, PassiveLevels: levels}
		if _, _, err := NewDefault().buildRolePassives(role); err == nil {
			t.Fatalf("未拒绝错误的被动等级 %v", levels)
		}
	}
	for _, row := range []glconf.BattlePassiveCfg{
		{GrowthField: "damage", GrowthStep: math.MaxInt32, DamageCoefficientPermille: 10},
		{GrowthField: "cooldown", GrowthStep: -1, TriggerCooldownMS: 18},
		{GrowthField: "extra", GrowthStep: 55, CfgID: 1202},
		{GrowthField: "param2", GrowthStep: 1, TriggerMode: glconf.PassiveTriggerJade, Params: []int32{1, 2}},
		{GrowthField: "duration", GrowthStep: 1},
		{GrowthField: "typo", GrowthStep: 1},
	} {
		if _, err := passiveAtLevel(&row, 20); err == nil {
			t.Fatalf("未拒绝错误的成长配置 %+v", row)
		}
	}
}

// TestPassiveGrowthCoreAndLinks 验证不同等级的冰爆、凝霜、碎冰、冰锥和玄冰甲分别按自己的成长结算。
func TestPassiveGrowthCoreAndLinks(t *testing.T) {
	levels := map[int32]int32{1001: 20, 1003: 10, 1004: 5, 1005: 3, 1006: 6}
	setup := leveledJadeSetup(t, levels, 1001, 1003, 1004, 1005, 1006)
	levels[1001] = 1
	b := startEventBattle(t, setup)
	eventAction(t, b, 0, "enemy", "basic")
	eventAction(t, b, 100, "enemy", "basic")
	for i, want := range []int64{207, 293} {
		start := int64(i*300 + 200)
		eventAction(t, b, start, "hero", "basic")
		eventAction(t, b, start+100, "hero", "basic")
		e := eventAction(t, b, start+200, "hero", "basic")
		if jadeEventAmount(e, 1001) != want || jadeStatusDuration(e, 1003) != 2900 ||
			jadeEventAmount(e, 1005) != 125 || jadeEventAmount(e, 1006) != 66 {
			t.Fatalf("第 %d 轮冰爆或联动成长错误 %v", i+1, e)
		}
	}
	// 与首个角色共用同一张表，不带等级时按一级重新编译。
	charges, links, err := NewDefault().buildRolePassives(&pb.Role{PassiveIds: []int32{1001, 1003}})
	if err != nil || charges[0].TriggerEffect.CoefficientPermille != 1500 || links[0].Status.DurationMS != 2000 {
		t.Fatalf("等级改变了共享伤害或状态 %v %v %v", err, charges, links)
	}
}

// TestPassiveGrowthCooldownAndParam 验证破阵的冷却和裂甲的持续时间各自成长，重复触发只使用本场副本。
func TestPassiveGrowthCooldownAndParam(t *testing.T) {
	setup := leveledJadeSetup(t, map[int32]int32{1101: 20, 1201: 20}, 1101, 1201)
	b := startEventBattle(t, setup)
	for i := int64(0); i < 3; i++ {
		eventAction(t, b, i*100, "hero", "basic")
	}
	if e := eventAction(t, b, 300, "hero", "basic"); jadeStatusDuration(e, 1101) != 3900 {
		t.Fatalf("裂甲持续时间未成长 %v", e)
	}
	for i := int64(4); i < 8; i++ {
		eventAction(t, b, i*100, "hero", "basic")
	}
	if e := eventAction(t, b, 4250, "hero", "basic"); jadeStatusDuration(e, 1101) != 0 {
		t.Fatalf("冷却前提前生效 %v", e)
	}
	if e := eventAction(t, b, 4350, "hero", "basic"); jadeStatusDuration(e, 1101) != 3900 {
		t.Fatalf("缩短后的冷却结束时未生效 %v", e)
	}
	if glconf.GetValidBattlePassive(1201).GetParams()[1] != 2000 || glconf.GetValidBattlePassive(1101).GetTriggerCooldownMS() != 5000 {
		t.Fatal("参数或冷却成长修改了共享配置")
	}
}

// TestPassiveGrowthSealAndCurse 验证封灵未驱散和禁咒成功驱散分别使用自己的等级。
func TestPassiveGrowthSealAndCurse(t *testing.T) {
	setup := leveledJadeSetup(t, map[int32]int32{1114: 4, 1227: 20}, 1114, 1227)
	if e := eventAction(t, startEventBattle(t, setup), 0, "hero", "spell"); jadeStatusDuration(e, 1114) != 1650 {
		t.Fatalf("无增益时未采用封灵持续时间 %v", e)
	}
	setup.Units[1].InitialStatus = []engine.StatusConfig{{
		ID: "buff", Kind: pb.StatusType_STATUS_TYPE_ATTRIBUTE_MODIFIER, DurationMS: 3000,
		Modifier: engine.AttributeModifier{AttackFlat: 10},
	}}
	if e := eventAction(t, startEventBattle(t, setup), 0, "hero", "spell"); jadeStatusDuration(e, 1114) != 2450 {
		t.Fatalf("驱散后未采用禁咒持续时间 %v", e)
	}
}

// TestPassiveGrowthExtra 验证固定种子下一级维持原数量，满级可额外充能或作用于第三个目标。
func TestPassiveGrowthExtra(t *testing.T) {
	for _, level := range []int32{1, 20} {
		levelUp := level == 20
		setup := leveledJadeSetup(t, map[int32]int32{1011: level}, 1001, 1002, 1011)
		b := startEventBattle(t, setup)
		for i := int64(0); i < 3; i++ {
			eventAction(t, b, i*100, "hero", "basic")
		}
		if e := eventAction(t, b, 300, "hero", "basic"); (jadeEventAmount(e, 1001) > 0) != levelUp {
			t.Fatalf("%d 级霜雷引额外充能不符 %v", level, e)
		}
		setup = leveledJadeSetup(t, map[int32]int32{1202: level}, 1101, 1202)
		jadeMoreEnemies(&setup)
		b = startEventBattle(t, setup)
		for i := int64(0); i < 4; i++ {
			eventAction(t, b, i*100, "hero", "basic")
		}
		if b.Controls()[3].GetDefense() != 12 || (b.Controls()[4].GetDefense() == 12) != levelUp {
			t.Fatalf("%d 级开路额外目标不符 %v", level, b.Controls())
		}
		setup = leveledJadeSetup(t, map[int32]int32{1219: level}, 1110, 1219)
		jadeMoreEnemies(&setup)
		setup.Units[1].MaxHP = 200
		b = startEventBattle(t, setup)
		eventAction(t, b, 0, "hero", "spell")
		eventAction(t, b, 100, "hero", "basic")
		b.AdvanceClock(1000)
		if b.UnitResults()[3].GetHp() != 4965 || (b.UnitResults()[4].GetHp() == 4965) != levelUp {
			t.Fatalf("%d 级燎原额外目标不符 %v", level, b.UnitResults())
		}
	}
}
