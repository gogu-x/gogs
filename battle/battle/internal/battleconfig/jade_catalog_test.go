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

// TestJadeSourceCatalog 验证正式表可编译全部分支和联动，单件携带与全量压力组合均能开战。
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
		if _, _, err := NewDefault().buildRolePassives(&pb.Role{RoleId: "single", PassiveIds: []int32{id}}); err != nil {
			t.Fatalf("%d %s: %v", id, row.GetName(), err)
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
