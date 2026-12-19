package battleconfig

import (
	"testing"

	"github.com/gogu-x/gogs/glconf"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
)

// TestBuildRolePassives 验证通用被动表编译核心积攒被动与修饰/联动被动，并拒绝非法或重复配置。
func TestBuildRolePassives(t *testing.T) {
	prevPassives := glconf.GetAllBattlePassiveCfg()
	prevStatuses := glconf.GetAllBattleStatusCfg()
	defer func() {
		_ = glconf.SetBattlePassiveCfgForTest(prevPassives)
		_ = glconf.SetBattleStatusConfigsForTest(prevStatuses)
	}()

	if err := glconf.SetBattleStatusConfigsForTest([]*glconf.BattleStatusCfg{
		{CfgID: 1, Kind: int32(pb.StatusType_STATUS_TYPE_STUN), DurationMS: 2000},
		{CfgID: 10, Kind: int32(pb.StatusType_STATUS_TYPE_ATTRIBUTE_MODIFIER), DurationMS: 2000, Modifier: []*pb_common.TypIDVal{{Typ: "battle_attribute", Id: 4, Val: -12}}},
	}); err != nil {
		t.Fatalf("install statuses: %v", err)
	}
	if err := glconf.SetBattlePassiveCfgForTest([]*glconf.BattlePassiveCfg{
		{CfgID: 1001, Name: "冰爆", EffectType: int32(pb.EffectType_EFFECT_TYPE_ICE_BURST), TriggerMode: glconf.PassiveTriggerCharge, TriggerThreshold: 3, GainPerHit: 1, DamageCoefficientPermille: 1500, TargetRule: int32(pb.TargetRule_TARGET_RULE_ENEMY_ALL)},
		{CfgID: 1002, Name: "天雷", EffectType: int32(pb.EffectType_EFFECT_TYPE_THUNDER), TriggerMode: glconf.PassiveTriggerCharge, TriggerThreshold: 3, GainPerHit: 1, DamageCoefficientPermille: 1500, TargetRule: int32(pb.TargetRule_TARGET_RULE_ENEMY_ALL)},
		{CfgID: 1003, Name: "凝霜", EffectType: int32(pb.EffectType_EFFECT_TYPE_ICE_BURST), TriggerMode: glconf.PassiveTriggerModify, SourcePassiveIDs: []int32{1001}, TargetRule: int32(pb.TargetRule_TARGET_RULE_ENEMY_ALL), StatusID: 10, StatusTargetRule: int32(pb.TargetRule_TARGET_RULE_ENEMY_ALL), TriggerEveryN: 1},
		{CfgID: 1011, Name: "霜雷引", TriggerMode: glconf.PassiveTriggerReact, SourcePassiveIDs: []int32{1001, 1002}, TargetRule: int32(pb.TargetRule_TARGET_RULE_SELF), BonusChargeGain: 1, TriggerEveryN: 1},
		{CfgID: 1012, Name: "劫霜鸣", TriggerMode: glconf.PassiveTriggerReact, SourcePassiveIDs: []int32{1001, 1002}, DamageCoefficientPermille: 1800, TargetRule: int32(pb.TargetRule_TARGET_RULE_ENEMY_ALL), StatusID: 1, StatusTargetRule: int32(pb.TargetRule_TARGET_RULE_ENEMY_ALL), TriggerEveryN: 1, ComboWindowMS: 3000},
	}); err != nil {
		t.Fatalf("install passives: %v", err)
	}

	compiler := &Compiler{}
	charges, synergies, err := compiler.buildRolePassives(&pb.Role{
		RoleId:     "hero-1",
		PassiveIds: []int32{1001, 1002, 1003, 1011, 1012},
	})
	if err != nil {
		t.Fatalf("buildRolePassives unexpected error: %v", err)
	}
	if len(charges) != 2 || charges[0].PassiveID != 1001 || charges[1].PassiveID != 1002 {
		t.Fatalf("unexpected charges: %+v", charges)
	}
	if len(synergies) != 3 || synergies[0].Status == nil || synergies[2].Condition.ComboWindowMS != 3000 {
		t.Fatalf("unexpected synergies: %+v", synergies)
	}
	if _, _, err := compiler.buildRolePassives(&pb.Role{RoleId: "hero-1", PassiveIds: []int32{1001, 1001}}); err == nil {
		t.Fatalf("expected error for duplicate passive id")
	}
	if _, _, err := compiler.buildRolePassives(&pb.Role{RoleId: "hero-1", PassiveIds: []int32{9999}}); err == nil {
		t.Fatalf("expected error for unknown passive id")
	}
}
