package itest

import (
	"testing"

	"github.com/gogu-x/gogs/game/play/internal/player"
	"github.com/gogu-x/gogs/game/play/internal/player/attr"
	"github.com/gogu-x/gogs/game/play/internal/player/talent"
	"github.com/gogu-x/gogs/glconf"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
)

// TestTalentAttrsFollowLearnAndReset 验证学习天赋加入节点词条，重置分支删除已学节点词条并保留根节点词条。
func TestTalentAttrsFollowLearnAndReset(t *testing.T) {
	installBuffConfig(t)
	steps := []error{
		glconf.SetTalentRuleCfgForTest([]*glconf.TalentRuleCfg{{CfgID: 1, BasePoints: 10, MaxPoints: 10}}),
		glconf.SetTalentBranchCfgForTest([]*glconf.TalentBranchCfg{{CfgID: 0}}),
		glconf.SetTalentNodeCfgForTest([]*glconf.TalentNodeCfg{
			{CfgID: 1, BranchID: 0, ParentID: -1, IsRoot: true, Buffs: []*pb_common.TypIDVal{{Typ: "buff", Id: buffHP, Val: 5}}},
			{CfgID: 2, BranchID: 0, ParentID: 1, PointCost: 1, Buffs: []*pb_common.TypIDVal{{Typ: "buff", Id: buffAttackPermille, Val: 8}}},
		}),
	}
	for _, err := range steps {
		if err != nil {
			t.Fatal(err)
		}
	}
	p := player.NewPlayerData(testUID)
	talents := func() map[int32]int64 { return buffValues(p.GetAttrMgr().TotalsOf(attr.KindTalent)) }
	if got := talents(); len(got) != 1 || got[buffHP] != 5 {
		t.Fatalf("新玩家应只有根节点词条: %v", got)
	}
	talent.Learn(p, 2)
	if got := talents(); got[buffHP] != 5 || got[buffAttackPermille] != 8 {
		t.Fatalf("学习后未加入节点词条: %v", got)
	}
	talent.Reset(p, -1)
	if got := talents(); len(got) != 1 || got[buffHP] != 5 {
		t.Fatalf("重置后应只保留根节点词条: %v", got)
	}
}
