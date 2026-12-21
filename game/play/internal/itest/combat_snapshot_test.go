package itest

import (
	"maps"
	"testing"

	"github.com/gogu-x/gogs/game/play/internal/logic"
	"github.com/gogu-x/gogs/game/play/internal/logic/combat"
	equiplogic "github.com/gogu-x/gogs/game/play/internal/logic/equipment"
	jadelogic "github.com/gogu-x/gogs/game/play/internal/logic/souljade"
	"github.com/gogu-x/gogs/game/play/internal/logic/talent"
	"github.com/gogu-x/gogs/game/play/internal/player/equipment"
	"github.com/gogu-x/gogs/game/play/internal/player/role"
	"github.com/gogu-x/gogs/game/play/internal/player/souljade"
	"github.com/gogu-x/gogs/glconf"
	"github.com/gogu-x/gogs/pb/cspb/pb_battle"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
	"google.golang.org/protobuf/proto"
)

// installCombatSnapshotConfig 安装角色、装备、天赋和魂玉被动的内存配置，测试结束后恢复各表。
func installCombatSnapshotConfig(t *testing.T) {
	t.Helper()
	installSoulJadeConfig(t)
	roles, skills, equips := glconf.GetAllBattleRoleCfg(), glconf.GetAllBattleSkillCfg(), glconf.GetAllBattleEquipCfg()
	monsters, groups, rules := glconf.GetAllBattleMonsterCfg(), glconf.GetAllBattleMonsterGroupCfg(), glconf.GetAllBattleRuleCfg()
	slots := glconf.GetAllEquipmentSlotCfg()
	talentRules, branches, nodes := glconf.GetAllTalentRuleCfg(), glconf.GetAllTalentBranchCfg(), glconf.GetAllTalentNodeCfg()
	t.Cleanup(func() {
		_ = glconf.SetBattleConfigsForTest(roles, skills, equips, monsters, groups, rules)
		_ = glconf.SetEquipmentSlotCfgForTest(slots)
		_ = glconf.SetTalentRuleCfgForTest(talentRules)
		_ = glconf.SetTalentBranchCfgForTest(branches)
		_ = glconf.SetTalentNodeCfgForTest(nodes)
	})
	ice := int32(pb_battle.EffectType_EFFECT_TYPE_ICE_BURST)
	steps := []error{
		glconf.SetEquipmentSlotCfgForTest([]*glconf.EquipmentSlotCfg{{CfgID: 1}}),
		glconf.SetBattleConfigsForTest(
			[]*glconf.BattleRoleCfg{{CfgID: 1, MaxHP: 1000, Attack: 100, Defense: 50, Speed: 100, ActiveSkillIDs: []int32{6, 6}}},
			append([]*glconf.BattleSkillCfg{
				{CfgID: 3, SkillID: 3, SkillType: glconf.SkillActive},
				{CfgID: 6, SkillID: 6, SkillType: glconf.SkillActive},
			}, jadeSkillBands(
				glconf.BattleSkillCfg{CfgID: 1101, SkillType: glconf.SkillPassive, ChargeKind: ice},
				glconf.BattleSkillCfg{CfgID: 1001, SkillType: glconf.SkillPassive, ChargeKind: ice},
				glconf.BattleSkillCfg{CfgID: 1004, SkillType: glconf.SkillPassive},
			)...),
			[]*glconf.BattleEquipCfg{{CfgID: 4001, Slot: 1, ActiveSkillID: 3, Modifier: []*pb_common.TypIDVal{
				{Typ: "buff", Id: buffAttack, Val: 20}, {Typ: "buff", Id: buffHP, Val: 25},
			}}}, nil, nil, nil),
		glconf.SetTalentRuleCfgForTest([]*glconf.TalentRuleCfg{{CfgID: 1, BasePoints: 1, MaxPoints: 1}}),
		glconf.SetTalentBranchCfgForTest([]*glconf.TalentBranchCfg{{CfgID: 1}}),
		glconf.SetTalentNodeCfgForTest([]*glconf.TalentNodeCfg{
			{CfgID: 1, BranchID: 1, ParentID: -1, IsRoot: true},
			{CfgID: 2, BranchID: 1, ParentID: 1, PointCost: 1, Buffs: []*pb_common.TypIDVal{{Typ: "buff", Id: buffAttackPermille, Val: 60}}},
		}),
		glconf.SetSoulJadeLevelCfgForTest([]*glconf.SoulJadeLevelCfg{
			glconf.GetSoulJadeLevelCfg(1),
			{CfgID: 2, AffixCount: 2, NewAffixPermille: 5, RefineMinPermille: 1, RefineMaxPermille: 100, AllowedAttributes: []int32{buffAttackPermille, buffDefPermille}},
		}),
		glconf.SetSoulJadeCfgForTest([]*glconf.SoulJadeCfg{
			{CfgID: testSoulJadeID, InnateEffectID: 1101, LevelSkillIDs: jadeBandIDs(1101)},
			{CfgID: 5002, InnateEffectID: 1004, LevelSkillIDs: jadeBandIDs(1004)},
			{CfgID: 5003, InnateEffectID: 1001, LevelSkillIDs: jadeBandIDs(1001)},
		}),
	}
	for _, err := range steps {
		if err != nil {
			t.Fatal(err)
		}
	}
}

// TestCombatSnapshotFromCurrentLoadout 验证直接读取玩家当前养成数据，按来源合并词条、去重技能并保持旧快照独立。
func TestCombatSnapshotFromCurrentLoadout(t *testing.T) {
	installCombatSnapshotConfig(t)
	p := logic.NewPlayerData(testUID)
	p.GetRoleMgr().SetCharacter(&role.Role{ID: "hero", ConfigID: 1, EquipmentIDs: []string{"sword"}})
	p.GetEquipmentMgr().AddItem(&equipment.Item{ID: "sword", ConfigID: 4001})
	p.GetTalentMgr().RecordLearned(2, nil)
	// 两种冰爆保留槽位靠前的 1101，1004 由第二颗玉独立提供。
	for i, item := range []*souljade.Item{
		{ID: "a", ConfigID: testSoulJadeID, Level: 1, Affixes: []*souljade.Affix{{Attribute: buffAttackPermille, Permille: 40}}},
		{ID: "b", ConfigID: 5002, Level: 2, Affixes: []*souljade.Affix{{Attribute: buffDefPermille, Permille: 10}}},
		{ID: "c", ConfigID: 5003, Level: 2, Affixes: []*souljade.Affix{{Attribute: buffDefPermille, Permille: 15}}},
	} {
		p.GetSoulJadeMgr().AddItem(item)
		p.GetSoulJadeMgr().SetSlot(int32(i+1), item.GetID())
	}
	equipped, code := equiplogic.BuildData(p)
	jades, talents := jadelogic.BuildData(p), talent.BuildData(p)
	if code != pb_common.ErrCode_OK || !maps.Equal(buffValues(equipped.GetBuffs()), map[int32]int64{buffHP: 25, buffAttack: 20}) ||
		!maps.Equal(buffValues(jades.GetBuffs()), map[int32]int64{buffAttackPermille: 40, buffDefPermille: 25}) ||
		!maps.Equal(buffValues(talents.GetBuffs()), map[int32]int64{buffAttackPermille: 60}) {
		t.Fatalf("模块属性错误，装备 %v，魂玉 %v，天赋 %v", equipped, jades, talents)
	}
	want := &pb_battle.Role{
		RoleId: "hero", RoleConfigId: 1, Equips: []*pb_battle.RoleEquip{{EquipId: "sword", EquipConfigId: 4001}},
		Skills: []*pb_battle.RoleSkill{
			{SkillConfigId: 6, Level: 1}, {SkillConfigId: 3, Level: 1},
			{SkillConfigId: 1101, Level: 1}, {SkillConfigId: jadeBandID(1004, 2), Level: 2},
		},
		Buffs: []*pb_common.BuffValue{{BuffId: buffHP, Value: 25}, {BuffId: buffAttack, Value: 20}, {BuffId: buffAttackPermille, Value: 100}, {BuffId: buffDefPermille, Value: 25}},
	}
	first, code := combat.BuildRole(p)
	if code != pb_common.ErrCode_OK || !proto.Equal(first, want) {
		t.Fatalf("首次战斗快照错误，code=%v got=%v want=%v", code, first, want)
	}
	if stats, code := combat.RoleStats(p); code != pb_common.ErrCode_OK || stats.GetMaxHp() != 1025 || stats.GetAttack() != 132 {
		t.Fatalf("面板应先加装备再合并魂玉与天赋的千分比，code=%v stats=%v", code, stats)
	}
	if restored, code := combat.BuildRole(p.DeepCopy()); code != pb_common.ErrCode_OK || !proto.Equal(restored, want) {
		t.Fatalf("从玩家副本直接组装的快照不一致，code=%v role=%v", code, restored)
	}

	// 被去重的冰爆不携带等级，升级也只能提升同一枚玉的被动。
	p.GetAssetMgr().Add(testEssenceID, 10)
	if code := jadelogic.Upgrade(p, "a"); code != pb_common.ErrCode_OK {
		t.Fatalf("升级失败 %v", code)
	}
	upgraded, code := combat.BuildRole(p)
	wantUpgrade := proto.Clone(want).(*pb_battle.Role)
	wantUpgrade.Skills[2].SkillConfigId, wantUpgrade.Skills[2].Level = jadeBandID(1101, 2), 2
	if code != pb_common.ErrCode_OK || !proto.Equal(upgraded, wantUpgrade) {
		t.Fatalf("升级后应仅改变对应被动的等级 %v %v", code, upgraded)
	}

	// 存档技能覆盖默认列表，和装备同号时保留存档等级。卸下魂玉后只剩天赋的攻击加成。
	p.GetRoleMgr().SetCharacter(&role.Role{ID: "hero", ConfigID: 1, EquipmentIDs: []string{"sword"}, Skills: []role.Skill{{ConfigID: 3, Level: 7}}})
	for slot := int32(1); slot <= 3; slot++ {
		p.GetSoulJadeMgr().SetSlot(slot, "")
	}
	next, code := combat.BuildRole(p)
	if code != pb_common.ErrCode_OK || len(next.GetSkills()) != 1 || next.GetSkills()[0].GetSkillConfigId() != 3 ||
		next.GetSkills()[0].GetLevel() != 7 || buffValues(next.GetBuffs())[buffAttackPermille] != 60 {
		t.Fatalf("养成变化后快照错误，code=%v role=%v", code, next)
	}
	if !proto.Equal(first, want) {
		t.Fatalf("新的战斗快照修改了旧快照，got=%v want=%v", first, want)
	}
}

// TestCombatSnapshotSkillSources 验证角色和装备只能携带主动技能，魂玉只能提供被动技能。
func TestCombatSnapshotSkillSources(t *testing.T) {
	installCombatSnapshotConfig(t)
	p := logic.NewPlayerData(testUID)
	for _, skill := range []role.Skill{
		{ConfigID: 1101, Level: 1}, {ConfigID: 9999, Level: 1},
		{ConfigID: 3, Level: 0},
	} {
		p.GetRoleMgr().SetCharacter(&role.Role{ID: "hero", ConfigID: 1, Skills: []role.Skill{skill}})
		if _, code := combat.BuildRole(p); code != pb_common.ErrCode_LOADOUT_UNAVAILABLE {
			t.Fatalf("角色不应携带技能 %+v，实际返回 %v", skill, code)
		}
	}

	// 模拟配置变更后，角色默认技能或装备附带技能变成被动。
	p.GetRoleMgr().SetCharacter(&role.Role{ID: "hero", ConfigID: 1})
	if err := glconf.SetBattleSkillCfgForTest([]*glconf.BattleSkillCfg{
		{CfgID: 6, SkillType: glconf.SkillPassive},
		{CfgID: 3, SkillType: glconf.SkillPassive},
		{CfgID: 1101, SkillType: glconf.SkillActive},
	}); err != nil {
		t.Fatal(err)
	}
	if _, code := combat.BuildRole(p); code != pb_common.ErrCode_LOADOUT_UNAVAILABLE {
		t.Fatalf("角色默认技能不应为被动，实际返回 %v", code)
	}
	p.GetRoleMgr().SetCharacter(&role.Role{ID: "hero", ConfigID: 1, EquipmentIDs: []string{"sword"}, Skills: []role.Skill{{ConfigID: 1101, Level: 1}}})
	p.GetEquipmentMgr().AddItem(&equipment.Item{ID: "sword", ConfigID: 4001})
	if _, code := combat.BuildRole(p); code != pb_common.ErrCode_EQUIPMENT_UNAVAILABLE {
		t.Fatalf("装备技能不应为被动，实际返回 %v", code)
	}
	p.GetSoulJadeMgr().AddItem(&souljade.Item{
		ID: "jade", ConfigID: testSoulJadeID, Level: 1,
		Affixes: []*souljade.Affix{{Attribute: buffAttackPermille, Permille: 10}},
	})
	p.GetSoulJadeMgr().SetSlot(1, "jade")
	if got := jadelogic.BattleBonuses(p); len(got.Skills) != 0 || len(got.Buffs) != 0 {
		t.Fatalf("绑定主动技能的魂玉不应提供战斗加成 %+v", got)
	}
}

// jadeBandID 返回测试技能在指定等级使用的档位编号：一级为技能本身，其余为编号 × 100 + 等级。
func jadeBandID(id, level int32) int32 {
	if level == 1 {
		return id
	}
	return id*100 + level
}

// jadeBandIDs 返回技能 1 至 20 级的档位编号，供魂玉表 level_skill_ids 使用。
func jadeBandIDs(id int32) []int32 {
	ids := make([]int32, 20)
	for i := range ids {
		ids[i] = jadeBandID(id, int32(i+1))
	}
	return ids
}

// jadeSkillBands 为每个被动生成 20 个共用技能编号的等级档位。
func jadeSkillBands(skills ...glconf.BattleSkillCfg) []*glconf.BattleSkillCfg {
	var rows []*glconf.BattleSkillCfg
	for _, skill := range skills {
		for level := int32(1); level <= 20; level++ {
			row := skill
			row.CfgID, row.SkillID = jadeBandID(skill.CfgID, level), skill.CfgID
			rows = append(rows, &row)
		}
	}
	return rows
}
