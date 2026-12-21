package engine

import (
	"testing"

	"github.com/gogu-x/gogs/glconf"
	"github.com/gogu-x/gogs/internal/configtest"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
)

// TestBuildSkillCooldownMS 验证编译时两种冷却保留毫秒精度，并拒绝负值。
func TestBuildSkillCooldownMS(t *testing.T) {
	configs := configtest.DamageSkills(t,
		configtest.DamageSkill{ID: 2, Coefficient: 1000, InitialCooldownMS: 1250, CooldownMS: 6350},
		configtest.DamageSkill{ID: 3, Coefficient: 1000, InitialCooldownMS: -1},
		configtest.DamageSkill{ID: 4, Coefficient: 1000, CooldownMS: -1},
	)
	if err := glconf.SetBattleSkillCfgForTest(configs); err != nil {
		t.Fatal(err)
	}
	compiler := NewCompiler()
	skill, err := compiler.BuildSkill(2)
	if err != nil || skill.InitialCooldownMS != 1250 || skill.CooldownMS != 6350 {
		t.Fatalf("冷却编译结果不符：%+v，错误：%v", skill, err)
	}
	for _, id := range []int32{3, 4} {
		if _, err := compiler.BuildSkill(id); err == nil {
			t.Fatalf("技能 %d 的负冷却未被拒绝", id)
		}
	}
}

// TestMonsterWindupMS 验证举刀时间来自配置，并且只作用于允许格挡的战斗中的怪物。
func TestMonsterWindupMS(t *testing.T) {
	roles, skills, equips := glconf.GetAllBattleRoleCfg(), glconf.GetAllBattleSkillCfg(), glconf.GetAllBattleEquipCfg()
	monsters, groups, rules := glconf.GetAllBattleMonsterCfg(), glconf.GetAllBattleMonsterGroupCfg(), glconf.GetAllBattleRuleCfg()
	t.Cleanup(func() {
		if err := glconf.SetBattleConfigsForTest(roles, skills, equips, monsters, groups, rules); err != nil {
			t.Error(err)
		}
	})
	// 3 号技能不再举刀，给另一个编号配置非整秒预告，防止编号或时长写死。
	if err := glconf.SetBattleConfigsForTest(
		[]*glconf.BattleRoleCfg{{CfgID: 1, BasicSkillID: 1, MaxHP: 100, Attack: 10, Speed: 100, DefaultPosition: 1}},
		configtest.DamageSkills(t, configtest.DamageSkill{ID: 3, Coefficient: 1000},
			configtest.DamageSkill{ID: 42, Coefficient: 1000, MonsterWindupMS: 1234}),
		nil, []*glconf.BattleMonsterCfg{{CfgID: 1, BasicSkillID: 1, ActiveSkillIDs: []int32{3, 42}, MaxHP: 100, Attack: 10, Speed: 100}},
		nil, nil,
	); err != nil {
		t.Fatal(err)
	}
	compiler := NewCompiler()
	for battleType, want := range map[pb.BattleType]int64{pb.BattleType_BATTLE_TYPE_TOWER: 1234, pb.BattleType_BATTLE_TYPE_STORY: 0} {
		monster, err := compiler.buildMonsterUnit(1, 1, battleType)
		if err != nil || len(monster.Skills.Active()) != 2 || monster.Skills.Active()[0].WindupMS != 0 || monster.Skills.Active()[1].WindupMS != want {
			t.Fatalf("怪物举刀时间与配置不符，玩法 %v，技能 %+v，错误 %v", battleType, monster.Skills.Active(), err)
		}
	}
	role, err := compiler.BuildEncounterRole(&pb.Role{RoleId: "hero", RoleConfigId: 1,
		Skills: []*pb.RoleSkill{{SkillConfigId: 42, Level: 1}}}, pb.BattleType_BATTLE_TYPE_TOWER)
	if err != nil || len(role.Skills.Active()) != 1 || role.Skills.Active()[0].WindupMS != 0 {
		t.Fatalf("玩家同编号技能应当立即生效，技能 %+v，错误 %v", role.Skills.Active(), err)
	}
}
