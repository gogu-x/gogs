package battleconfig

import (
	"math"
	"slices"
	"testing"

	"github.com/gogu-x/gogs/battle/battle/internal/engine"
	"github.com/gogu-x/gogs/glconf"
	"github.com/gogu-x/gogs/internal/configtest"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
)

// installDamageModifiers 使用正式属性表和可同时出现在首领点、普通点的双怪编组。
func installDamageModifiers(t *testing.T) {
	t.Helper()
	installPassiveEffects(t)
	buffs, maps, points := glconf.GetAllBuffCfg(), glconf.GetAllRealmMapCfg(), glconf.GetAllRealmPointCfg()
	roles, skills, equips := glconf.GetAllBattleRoleCfg(), glconf.GetAllBattleSkillCfg(), glconf.GetAllBattleEquipCfg()
	monsters, groups, rules := glconf.GetAllBattleMonsterCfg(), glconf.GetAllBattleMonsterGroupCfg(), glconf.GetAllBattleRuleCfg()
	t.Cleanup(func() {
		_ = glconf.SetBuffCfgForTest(buffs)
		_ = glconf.SetRealmMapCfgForTest(maps)
		_ = glconf.SetRealmPointCfgForTest(points)
		_ = glconf.SetBattleConfigsForTest(roles, skills, equips, monsters, groups, rules)
	})
	for _, err := range []error{
		glconf.SetBuffCfgForTest(configtest.Rows[glconf.BuffCfg](t, "../../../../../glconf")),
		glconf.SetRealmMapCfgForTest([]*glconf.RealmMapCfg{{CfgID: 1, RealmID: "test", LayoutID: 4}}),
		glconf.SetRealmPointCfgForTest([]*glconf.RealmPointCfg{
			{CfgID: 1, LayoutID: 3, PointID: 1, MonsterGroupID: 1, Kind: "boss"},
			{CfgID: 2, LayoutID: 4, PointID: 1, MonsterGroupID: 1, Kind: "monster"},
			{CfgID: 3, LayoutID: 4, PointID: 2, MonsterGroupID: 1, Kind: "boss"},
		}),
		glconf.SetBattleConfigsForTest(
			[]*glconf.BattleRoleCfg{{CfgID: 1, MaxHP: 1000, Attack: 100, Speed: 100, DefaultPosition: 1, BasicSkillID: 1}},
			[]*glconf.BattleSkillCfg{{CfgID: 1, TargetRule: int32(pb.TargetRule_TARGET_RULE_ENEMY_SINGLE), Effects: []*pb_common.TypIDVal{{Typ: "battle_damage", Pro: 1000}}}},
			nil,
			[]*glconf.BattleMonsterCfg{{CfgID: 1, MaxHP: 5000, Attack: 500, Speed: 100, BasicSkillID: 1}},
			[]*glconf.BattleMonsterGroupCfg{{CfgID: 1, Members: []*pb_common.TypIDVal{{Typ: "battle_monster", Id: 1, Val: 1}, {Typ: "battle_monster", Id: 1, Val: 2}}}},
			[]*glconf.BattleRuleCfg{
				{BattleType: int32(pb.BattleType_BATTLE_TYPE_BOSS), ATBThreshold: 10000},
				{BattleType: int32(pb.BattleType_BATTLE_TYPE_REALM), ATBThreshold: 10000},
				{BattleType: int32(pb.BattleType_BATTLE_TYPE_TOWER), ATBThreshold: 10000},
			},
		),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
}

// TestCompiledDamageModifiers 验证开战快照中的属性只作用于对应目标、核心和伤害来源。
func TestCompiledDamageModifiers(t *testing.T) {
	installDamageModifiers(t)
	role := &pb.Role{RoleId: "hero", RoleConfigId: 1, PassiveIds: []int32{1001, 1002, 1005},
		Buffs: []*pb_common.BuffValue{
			{BuffId: 502, Value: 100}, {BuffId: 502, Value: 100}, {BuffId: 602, Value: 200},
			{BuffId: 702, Value: 300}, {BuffId: 802, Value: 400},
		},
	}
	compiler := NewDefault()
	for _, tc := range []struct {
		mode  pb.BattleType
		point int32
		boss  bool
	}{
		{pb.BattleType_BATTLE_TYPE_TOWER, 0, false},
		{pb.BattleType_BATTLE_TYPE_REALM, 1, false},
		{pb.BattleType_BATTLE_TYPE_REALM, 2, true},
		{pb.BattleType_BATTLE_TYPE_BOSS, 0, true},
	} {
		req := &pb.StartBattleReq{UID: 1, BattleType: tc.mode, MonsterGroupConfigId: 1, AttackerRoles: []*pb.Role{role}}
		if tc.point > 0 {
			req.RealmId, req.RealmPointId = "test", tc.point
		}
		setup, err := compiler.Compile("jade", 1, req)
		if err != nil {
			t.Fatal(err)
		}
		if setup.Units[1].Boss != tc.boss || setup.Units[2].Boss {
			t.Fatalf("首领判定错误 %+v", tc)
		}
		b, err := engine.NewBattle(setup)
		if err != nil {
			t.Fatal(err)
		}
		if ack := b.ApplyInput(&pb.BattleInputReq{BattleId: b.ID(), UnitId: "monster-1-1", SkillId: "1", Sequence: 1}, pb.BattleTeam_BATTLE_TEAM_DEFENDER); ack.GetCode() != pb_common.ErrCode_OK {
			t.Fatal(ack)
		}
		b.Flush()
		for seq := uint64(1); seq <= 3; seq++ {
			b.AdvanceClock(int64(seq-1) * 100)
			if ack := b.ApplyInput(&pb.BattleInputReq{BattleId: b.ID(), UnitId: "hero", TargetId: "monster-1-1", SkillId: "1", Sequence: seq}, pb.BattleTeam_BATTLE_TEAM_ATTACKER); ack.GetCode() != pb_common.ErrCode_OK {
				t.Fatal(ack)
			}
		}
		var hits, heals []int64
		for _, e := range b.Flush() {
			switch e.GetType() {
			case pb.BattleEventType_BATTLE_EVENT_TYPE_DAMAGE:
				hits = append(hits, e.GetAmount())
			case pb.BattleEventType_BATTLE_EVENT_TYPE_HEAL:
				if e.GetTargetId() != "hero" || len(e.GetTriggeredPassiveIds()) != 0 || e.GetAmount() != e.GetHpAfter()-e.GetHpBefore() {
					t.Fatalf("吸血战报错误 %v", e)
				}
				heals = append(heals, e.GetAmount())
			}
		}
		// 三次普攻，双目标冰爆，单目标冰锥（只吃首领加成），双目标天雷。
		want := []int64{100, 100, 100, 195, 195, 120, 210, 210}
		if tc.boss {
			want = []int64{120, 120, 120, 225, 195, 144, 240, 210}
		}
		if !slices.Equal(hits, want) || len(heals) != len(want) {
			t.Fatalf("伤害或吸血次数错误 %+v 伤害 %v 吸血 %v", tc, hits, heals)
		}
		for i, amount := range want {
			if heals[i] != amount/5 {
				t.Fatalf("第 %d 次伤害 %d 吸血 %d", i+1, amount, heals[i])
			}
		}
	}
}

// TestInvalidDamageModifiers 验证负数、累加溢出和不应用于战斗的合道属性无法进入结算。
func TestInvalidDamageModifiers(t *testing.T) {
	installDamageModifiers(t)
	for _, buffs := range [][]*pb_common.BuffValue{
		{{BuffId: 502, Value: -1}},
		{{BuffId: 602, Value: math.MaxInt64 - 1000}, {BuffId: 702, Value: 1}},
		{{BuffId: 802, Value: math.MaxInt64}, {BuffId: 802, Value: 1}},
		{{BuffId: 902, Value: 12}},
	} {
		if _, err := applyBuffs([attributeCount]int64{}, buffs); err == nil {
			t.Fatalf("错误接收了属性 %v", buffs)
		}
	}
}
