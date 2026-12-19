package itest

import (
	"testing"

	"github.com/gogu-x/gogs/game/play/internal/logic"
	"github.com/gogu-x/gogs/game/play/internal/logic/talent"
	"github.com/gogu-x/gogs/glconf"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
)

// TestTalentAttrsFollowLearnAndReset 验证学习天赋加入节点词条，重置分支删除已学节点词条并保留根节点词条。
func TestTalentAttrsFollowLearnAndReset(t *testing.T) {
	installBuffConfig(t)
	previousRules := glconf.GetAllTalentRuleCfg()
	previousBranches := glconf.GetAllTalentBranchCfg()
	previousNodes := glconf.GetAllTalentNodeCfg()
	t.Cleanup(func() {
		_ = glconf.SetTalentRuleCfgForTest(previousRules)
		_ = glconf.SetTalentBranchCfgForTest(previousBranches)
		_ = glconf.SetTalentNodeCfgForTest(previousNodes)
	})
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
	p := logic.NewPlayerData(testUID)
	talents := func() map[int32]int64 { return buffValues(talent.BuildData(p).GetBuffs()) }
	if got := talents(); len(got) != 1 || got[buffHP] != 5 {
		t.Fatalf("新玩家应只有根节点词条: %v", got)
	}
	if code := talent.Learn(p, 2); code != pb_common.ErrCode_OK {
		t.Fatalf("学习天赋失败: %v", code)
	}
	revision := p.Revision()
	if code := talent.Learn(p, 2); code != pb_common.ErrCode_TALENT_ALREADY_LEARNED || p.Revision() != revision {
		t.Fatalf("重复学习应被拒绝且不修改玩家: code=%v revision=%v", code, p.Revision())
	}
	if got := talents(); got[buffHP] != 5 || got[buffAttackPermille] != 8 {
		t.Fatalf("学习后未加入节点词条: %v", got)
	}
	if code := talent.Reset(p, -1); code != pb_common.ErrCode_OK {
		t.Fatalf("重置天赋失败: %v", code)
	}
	if got := talents(); len(got) != 1 || got[buffHP] != 5 {
		t.Fatalf("重置后应只保留根节点词条: %v", got)
	}
}
