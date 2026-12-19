package battleconfig

import (
	"testing"

	"github.com/gogu-x/gogs/glconf"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
)

// TestBuildSkillCooldownMS 验证编译时两种冷却保留毫秒精度，并拒绝负值。
func TestBuildSkillCooldownMS(t *testing.T) {
	roles, skills, equips := glconf.GetAllBattleRoleCfg(), glconf.GetAllBattleSkillCfg(), glconf.GetAllBattleEquipCfg()
	monsters, groups, rules := glconf.GetAllBattleMonsterCfg(), glconf.GetAllBattleMonsterGroupCfg(), glconf.GetAllBattleRuleCfg()
	t.Cleanup(func() {
		if err := glconf.SetBattleConfigsForTest(roles, skills, equips, monsters, groups, rules); err != nil {
			t.Error(err)
		}
	})
	configs := []*glconf.BattleSkillCfg{
		{CfgID: 1, InitialCooldownMS: 1250, CooldownMS: 6350},
		{CfgID: 2, InitialCooldownMS: -1},
		{CfgID: 3, CooldownMS: -1},
	}
	for _, cfg := range configs {
		cfg.TargetRule = int32(pb.TargetRule_TARGET_RULE_ENEMY_SINGLE)
		cfg.Effects = []*pb_common.TypIDVal{{Typ: "battle_damage", Pro: 1000}}
	}
	if err := glconf.SetBattleConfigsForTest(nil, configs, nil, nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	compiler := NewDefault()
	skill, err := compiler.BuildSkill(1)
	if err != nil || skill.InitialCooldownMS != 1250 || skill.CooldownMS != 6350 {
		t.Fatalf("冷却编译结果不符：%+v，错误：%v", skill, err)
	}
	for _, id := range []int32{2, 3} {
		if _, err := compiler.BuildSkill(id); err == nil {
			t.Fatalf("技能 %d 的负冷却未被拒绝", id)
		}
	}
}
