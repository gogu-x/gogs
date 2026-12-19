package battleconfig

import (
	"math"
	"testing"

	"github.com/gogu-x/gogs/battle/battle/internal/engine"
	"github.com/gogu-x/gogs/glconf"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
)

// installTestBuffs 安装四种属性的固定值和千分比词条配置。
func installTestBuffs(t *testing.T) {
	t.Helper()
	var buffs []*glconf.BuffCfg
	for attr := int32(1); attr <= 4; attr++ {
		buffs = append(buffs,
			&glconf.BuffCfg{CfgID: attr*100 + glconf.BuffValueFlat, Attr: attr, ValueType: glconf.BuffValueFlat},
			&glconf.BuffCfg{CfgID: attr*100 + glconf.BuffValuePermille, Attr: attr, ValueType: glconf.BuffValuePermille})
	}
	if err := glconf.SetBuffCfgForTest(buffs); err != nil {
		t.Fatal(err)
	}
}

// testBuffs 是测试角色的属性词条：生命 +200、攻击 +20，四项属性分别加成 10%、25%、20%、10%。
func testBuffs() []*pb_common.BuffValue {
	return []*pb_common.BuffValue{
		{BuffId: 101, Value: 200}, {BuffId: 102, Value: 100}, {BuffId: 201, Value: 20}, {BuffId: 202, Value: 250},
		{BuffId: 302, Value: 200}, {BuffId: 402, Value: 100},
	}
}

// TestBuffsApplyFlatBeforePermilleExactlyOnce 验证属性按“(基础 + 固定值) × (1 + 千分比)”计算，装备配置不会被重复叠加。
func TestBuffsApplyFlatBeforePermilleExactlyOnce(t *testing.T) {
	installTestBuffs(t)
	role := &glconf.BattleRoleCfg{MaxHP: 1000, Attack: 100, Defense: 50, Speed: 100}
	equips := []*glconf.BattleEquipCfg{{Modifier: []*pb_common.TypIDVal{{Typ: "buff", Id: 101, Val: 200}, {Typ: "buff", Id: 201, Val: 20}}}}
	actual, err := (configuredRoleStatCalculator{}).Calculate(&pb.Role{Buffs: testBuffs()}, role, equips)
	if err != nil {
		t.Fatal(err)
	}
	if actual.GetMaxHP() != 1320 || actual.GetAttack() != 150 || actual.GetDefense() != 60 || actual.GetSpeed() != 110 {
		t.Fatalf("incorrect buff calculation: %+v", actual)
	}
	base, err := (configuredRoleStatCalculator{}).Calculate(&pb.Role{}, role, equips)
	if err != nil || base.GetMaxHP() != 1000 || base.GetAttack() != 100 {
		t.Fatalf("装备属性应由游戏服计入 Buffs，不应再从装备配置叠加: %+v", base)
	}
}

// TestBuffsRejectInvalidValues 验证未配置的词条、负数值和溢出都会被拒绝。
func TestBuffsRejectInvalidValues(t *testing.T) {
	installTestBuffs(t)
	base := [attributeCount]int64{100, 100, 100, 100}
	for _, buffs := range [][]*pb_common.BuffValue{
		{{BuffId: 999, Value: 1}},
		{{BuffId: 202, Value: -1}},
		{{BuffId: 201, Value: math.MaxInt64}},
		{{BuffId: 202, Value: math.MaxInt64}},
	} {
		if _, err := applyBuffs(base, buffs); err == nil {
			t.Fatalf("invalid buffs accepted: %v", buffs)
		}
	}
	if actual, err := applyBuffs(base, []*pb_common.BuffValue{{BuffId: 202, Value: 10001}}); err != nil || actual.GetAttack() != 1100 {
		t.Fatal("configured modifier was limited by an arbitrary gameplay cap")
	}
}

// TestCompiledBattleIgnoresLaterRequestAndConfigurationMutations 验证编译完成后的战斗数据独立于原请求和配置。
func TestCompiledBattleIgnoresLaterRequestAndConfigurationMutations(t *testing.T) {
	installTestBuffs(t)
	roleConfig := &glconf.BattleRoleCfg{CfgID: 1, MaxHP: 1000, Attack: 100, Defense: 50, Speed: 100, DefaultPosition: 1, BasicSkillID: 1}
	monsterConfig := &glconf.BattleMonsterCfg{CfgID: 1, MaxHP: 1000, Attack: 100, Defense: 50, Speed: 100, BasicSkillID: 1}
	equipConfig := &glconf.BattleEquipCfg{CfgID: 77, Modifier: []*pb_common.TypIDVal{{Typ: "buff", Id: 101, Val: 200}, {Typ: "buff", Id: 201, Val: 20}, {Typ: "buff", Id: 301, Val: 10}, {Typ: "buff", Id: 401, Val: 5}}}
	if err := glconf.SetBattleConfigsForTest(
		[]*glconf.BattleRoleCfg{roleConfig},
		[]*glconf.BattleSkillCfg{{CfgID: 1, TargetRule: int32(pb.TargetRule_TARGET_RULE_ENEMY_SINGLE), Effects: []*pb_common.TypIDVal{{Typ: "battle_damage", Pro: 1000}}}},
		[]*glconf.BattleEquipCfg{equipConfig},
		[]*glconf.BattleMonsterCfg{monsterConfig},
		[]*glconf.BattleMonsterGroupCfg{{CfgID: 1, Members: []*pb_common.TypIDVal{{Typ: "battle_monster", Id: 1, Val: 1}}}},
		[]*glconf.BattleRuleCfg{{BattleType: int32(pb.BattleType_BATTLE_TYPE_TOWER), ATBThreshold: 1000, CritMultiplierPermille: 1500}},
	); err != nil {
		t.Fatal(err)
	}
	role := &pb.Role{RoleId: "player", RoleConfigId: 1, CultivationRealmId: 8, Equips: []*pb.RoleEquip{{EquipId: "blade", EquipConfigId: 77}},
		Buffs: testBuffs()}
	request := &pb.StartBattleReq{BattleType: pb.BattleType_BATTLE_TYPE_TOWER, AttackerRoles: []*pb.Role{role}, MonsterGroupConfigId: 1}
	compiler := NewDefault()
	emptyLoadout := &pb.StartBattleReq{BattleType: pb.BattleType_BATTLE_TYPE_TOWER, AttackerRoles: []*pb.Role{{RoleId: "new-player", RoleConfigId: 1, Level: 1, Star: 1}}, MonsterGroupConfigId: 1}
	emptySetup, err := compiler.Compile("new-player", 1, emptyLoadout)
	if err != nil {
		t.Fatal(err)
	}
	emptyBattle, err := engine.NewBattle(emptySetup)
	if err != nil {
		t.Fatal(err)
	}
	if units := emptyBattle.UnitResults(); units[1].GetCultivationRealmId() != 0 {
		t.Fatalf("未配置境界的怪物应该保留默认显示：%v", units)
	}
	if _, err := exerciseInput(t, emptyBattle); err != nil {
		t.Fatal(err)
	}
	monsterConfig.CultivationRealmID = 16
	setup, err := compiler.Compile("snapshot-isolation", 7, request)
	if err != nil {
		t.Fatal(err)
	}
	preview, err := compiler.CalculateRoleAttributes(role)
	if err != nil {
		t.Fatal(err)
	}
	compiled := setup.Units[0]
	if actual := [4]int64{compiled.MaxHP, compiled.Attack, compiled.Defense, compiled.Speed}; actual != [4]int64{preview.GetMaxHP(), preview.GetAttack(), preview.GetDefense(), preview.GetSpeed()} {
		t.Fatalf("read-only attributes differ from actual battle compilation: %v", actual)
	}
	control, err := engine.NewBattle(setup)
	if err != nil {
		t.Fatal(err)
	}
	if units := control.UnitResults(); units[0].GetCultivationRealmId() != 8 || units[1].GetCultivationRealmId() != 16 {
		t.Fatalf("开场快照应该分别携带角色和怪物的境界：%v", units)
	}
	expected, err := exerciseInput(t, control)
	if err != nil {
		t.Fatal(err)
	}
	running, err := engine.NewBattle(setup)
	if err != nil {
		t.Fatal(err)
	}

	role.Buffs = []*pb_common.BuffValue{{BuffId: 102, Value: 5000}, {BuffId: 202, Value: 5000}, {BuffId: 302, Value: 5000}, {BuffId: 402, Value: 5000}}
	role.Equips = nil
	role.CultivationRealmId = 9
	monsterConfig.CultivationRealmID = 19
	roleConfig.MaxHP = 9999
	roleConfig.Attack = 9999
	roleConfig.Defense = 9999
	roleConfig.Speed = 9999
	equipConfig.Modifier[0].Val = 9999
	actual, err := exerciseInput(t, running)
	if err != nil {
		t.Fatal(err)
	}
	if actual.GetChecksum() != expected.GetChecksum() {
		t.Fatal("an existing battle observed later request or configuration changes")
	}
	next, err := compiler.Compile("next-battle", 8, request)
	if err != nil {
		t.Fatal(err)
	}
	if next.Units[0].Attack == compiled.Attack {
		t.Fatal("a new battle did not compile updated input")
	}
	if actual.GetUnits()[0].GetCultivationRealmId() != 8 || next.Units[0].CultivationRealmID != 9 {
		t.Fatal("突破应该只影响新战斗的入场境界")
	}
	if actual.GetUnits()[1].GetCultivationRealmId() != 16 || next.Units[1].CultivationRealmID != 19 {
		t.Fatal("怪物境界配置变化应该只影响新战斗")
	}
}

// exerciseInput 用实际普攻验证已编译快照的结算效果。
func exerciseInput(t *testing.T, b *engine.Battle) (engine.Result, error) {
	t.Helper()
	control := b.Controls()[0]
	ack := b.ApplyInput(&pb.BattleInputReq{BattleId: b.ID(), UnitId: control.GetUnitId(), SkillId: control.GetBasicSkill(), Sequence: 1}, pb.BattleTeam_BATTLE_TEAM_ATTACKER)
	if ack.GetCode() != pb_common.ErrCode_OK {
		t.Fatal(ack)
	}
	return b.Finalize()
}
