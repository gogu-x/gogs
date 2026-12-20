package battleconfig

import (
	"testing"

	"github.com/gogu-x/gogs/battle/battle/internal/engine"
	"github.com/gogu-x/gogs/glconf"
	"github.com/gogu-x/gogs/internal/configtest"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
)

// jadeSourceRows 从正式配置读取所有战斗被动，供实战测试共用。
func jadeSourceRows(t *testing.T) []*glconf.BattlePassiveCfg {
	t.Helper()
	return configtest.Rows[glconf.BattlePassiveCfg](t, "../../../../../glconf")
}

// TestJadeSourceCatalog 验证正式表可编译全部独立魂玉和联动，单件携带与全量压力组合均能开战。
func TestJadeSourceCatalog(t *testing.T) {
	rows := jadeSourceRows(t)
	installPassiveEffects(t)
	if err := glconf.SetBattlePassiveCfgForTest(rows); err != nil {
		t.Fatal(err)
	}
	var ids []int32
	for _, row := range rows {
		id := row.GetCfgID()
		if id < 1001 || id > 1012 && row.GetTriggerMode() != glconf.PassiveTriggerJade {
			continue
		}
		ids = append(ids, id)
		for level := int32(1); level <= 20; level++ {
			role := &pb.Role{RoleId: "single", PassiveIds: []int32{id}, PassiveLevels: map[int32]int32{id: level}}
			if _, _, err := NewDefault().buildRolePassives(role); err != nil {
				t.Fatalf("%d %s 等级 %d 编译错误 %v", id, row.GetName(), level, err)
			}
		}
		if row.GetTriggerMode() == glconf.PassiveTriggerJade {
			bad := append(append([]int32(nil), row.GetParams()...), 99)
			if _, err := engine.NewJadePassive(id, 0, bad); err == nil {
				t.Fatalf("%d 误接受错误的参数长度", id)
			}
		}
	}
	if len(ids) != 80 {
		t.Fatalf("魂玉配置应含80种效果，实际 %d", len(ids))
	}
	b := newPassiveEffectBattle(t, ids...)
	for i := uint64(1); i <= 6; i++ {
		b.AdvanceClock(int64(i-1) * 1000)
		ack := b.ApplyInput(&pb.BattleInputReq{BattleId: b.ID(), UnitId: "hero", SkillId: "basic", Sequence: i}, pb.BattleTeam_BATTLE_TEAM_ATTACKER)
		if ack.GetCode() != pb_common.ErrCode_OK {
			t.Fatal(ack)
		}
	}
	b.AdvanceClock(11000)
	if _, err := b.Finalize(); err != nil {
		t.Fatal(err)
	}
}

// TestIndependentJadeCombos 验证两组主玉各自搭配两颗联动玉时，六个被动均能在同一场战斗中生效。
func TestIndependentJadeCombos(t *testing.T) {
	rows := configtest.Rows[glconf.SoulJadeCfg](t, "../../../../../glconf")
	jades := make(map[int32]int32, len(rows))
	for _, row := range rows {
		jades[row.GetCfgID()] = row.GetInnateEffectID()
	}
	// 冰爆、冰锥、玄冰甲与双刃、血刃、剑影分别覆盖积攒被动和普攻联动。
	setup := jadeTestSetup(t, jades[5007], jades[5023], jades[5024], jades[5005], jades[5039], jades[5040])
	b := startEventBattle(t, setup)
	eventAction(t, b, 0, "enemy", "basic")
	eventAction(t, b, 100, "enemy", "basic")
	eventAction(t, b, 200, "hero", "basic")
	eventAction(t, b, 300, "hero", "basic")
	ice := eventAction(t, b, 400, "hero", "basic")
	if jadeEventAmount(ice, 1001) != 150 || jadeEventAmount(ice, 1005) != 120 || jadeEventAmount(ice, 1006) != 60 ||
		b.Controls()[0].GetDefense() != 32 {
		t.Fatalf("冰爆、冰锥、玄冰甲应同时生效 %v", ice)
	}
	blade := eventAction(t, b, 500, "hero", "basic")
	if jadeEventAmount(blade, 1209) != 52 || jadeEventAmount(blade, 1210) != 75 || b.UnitResults()[0].GetHp() != 912 {
		t.Fatalf("双刃必暴后血刃、剑影应同时生效 %v", blade)
	}
}
