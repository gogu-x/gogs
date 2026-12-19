package battleconfig

import (
	"slices"
	"testing"

	"github.com/gogu-x/gogs/battle/battle/internal/engine"
	"github.com/gogu-x/gogs/battle/battle/internal/skilleffect"
	"github.com/gogu-x/gogs/glconf"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
)

// installPassiveEffects 安装冰雷被动和关联状态的内存配置，用例结束后恢复原表。
func installPassiveEffects(t *testing.T) {
	t.Helper()
	oldPassives, oldStatuses := glconf.GetAllBattlePassiveCfg(), glconf.GetAllBattleStatusCfg()
	t.Cleanup(func() {
		if err := glconf.SetBattleStatusConfigsForTest(oldStatuses); err != nil {
			t.Error(err)
		}
		if err := glconf.SetBattlePassiveCfgForTest(oldPassives); err != nil {
			t.Error(err)
		}
	})
	const (
		attr    = int32(pb.StatusType_STATUS_TYPE_ATTRIBUTE_MODIFIER)
		ice     = int32(pb.EffectType_EFFECT_TYPE_ICE_BURST)
		thunder = int32(pb.EffectType_EFFECT_TYPE_THUNDER)
		all     = int32(pb.TargetRule_TARGET_RULE_ENEMY_ALL)
		one     = int32(pb.TargetRule_TARGET_RULE_ENEMY_SINGLE)
		self    = int32(pb.TargetRule_TARGET_RULE_SELF)
	)
	if err := glconf.SetBattleStatusConfigsForTest([]*glconf.BattleStatusCfg{
		{CfgID: 1, Kind: int32(pb.StatusType_STATUS_TYPE_STUN), DurationMS: 2000},
		{CfgID: 2, Kind: int32(pb.StatusType_STATUS_TYPE_SILENCE), DurationMS: 2000},
		{CfgID: 5, Kind: attr, DurationMS: 3000, Modifier: []*pb_common.TypIDVal{{Typ: "battle_attribute", Id: 2, Val: 12}, {Typ: "battle_attribute", Id: 4, Val: 12}}},
		{CfgID: 10, Kind: attr, DurationMS: 2000, Modifier: []*pb_common.TypIDVal{{Typ: "battle_attribute", Id: 4, Val: -12}}},
		{CfgID: 15, Kind: attr, DurationMS: 2000, Modifier: []*pb_common.TypIDVal{{Typ: "battle_attribute", Id: 3, Val: -8}}},
		{CfgID: 20, Kind: attr, DurationMS: 3000, Modifier: []*pb_common.TypIDVal{{Typ: "battle_attribute", Id: 3, Val: 12}}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := glconf.SetBattlePassiveCfgForTest([]*glconf.BattlePassiveCfg{
		{CfgID: 1001, EffectType: ice, TriggerMode: glconf.PassiveTriggerCharge, TriggerThreshold: 3, GainPerHit: 1, DamageCoefficientPermille: 1500, TargetRule: all},
		{CfgID: 1002, EffectType: thunder, TriggerMode: glconf.PassiveTriggerCharge, TriggerThreshold: 3, GainPerHit: 1, DamageCoefficientPermille: 1500, TargetRule: all},
		{CfgID: 1003, EffectType: ice, TriggerMode: glconf.PassiveTriggerModify, SourcePassiveIDs: []int32{1001}, TriggerEveryN: 1, TargetRule: all, StatusID: 10, StatusTargetRule: all},
		{CfgID: 1004, EffectType: ice, TriggerMode: glconf.PassiveTriggerModify, SourcePassiveIDs: []int32{1001}, TriggerEveryN: 1, TargetRule: all, BonusDamagePermille: 800, RequireTargetDebuff: 1},
		{CfgID: 1005, EffectType: ice, TriggerMode: glconf.PassiveTriggerReact, SourcePassiveIDs: []int32{1001}, TriggerEveryN: 1, TargetRule: one, DamageCoefficientPermille: 1200},
		{CfgID: 1006, EffectType: ice, TriggerMode: glconf.PassiveTriggerReact, SourcePassiveIDs: []int32{1001}, TriggerEveryN: 1, TargetRule: self, HealCoefficientPermille: 500, StatusID: 20, StatusTargetRule: self},
		{CfgID: 1007, EffectType: thunder, TriggerMode: glconf.PassiveTriggerReact, SourcePassiveIDs: []int32{1002}, TriggerEveryN: 1, TargetRule: self, StatusID: 5, StatusTargetRule: self},
		{CfgID: 1008, EffectType: thunder, TriggerMode: glconf.PassiveTriggerModify, SourcePassiveIDs: []int32{1002}, TriggerEveryN: 1, TargetRule: all, StatusID: 15, StatusTargetRule: all},
		{CfgID: 1009, EffectType: thunder, TriggerMode: glconf.PassiveTriggerModify, SourcePassiveIDs: []int32{1002}, TriggerEveryN: 2, TargetRule: all, BonusDamagePermille: 1500},
		{CfgID: 1010, EffectType: thunder, TriggerMode: glconf.PassiveTriggerModify, SourcePassiveIDs: []int32{1002}, TriggerEveryN: 1, TargetRule: one, StatusID: 2, StatusTargetRule: one},
		{CfgID: 1011, TriggerMode: glconf.PassiveTriggerReact, SourcePassiveIDs: []int32{1001, 1002}, TriggerEveryN: 1, TargetRule: self, BonusChargeGain: 1},
		{CfgID: 1012, TriggerMode: glconf.PassiveTriggerReact, SourcePassiveIDs: []int32{1001, 1002}, TriggerEveryN: 1, TargetRule: all, DamageCoefficientPermille: 1800, ComboWindowMS: 3000, StatusID: 1, StatusTargetRule: all},
	}); err != nil {
		t.Fatal(err)
	}
}

// newPassiveEffectBattle 编译被动并以默认策略创建无浮动、无暴击的双目标战斗。
func newPassiveEffectBattle(t *testing.T, ids ...int32) *engine.Battle {
	t.Helper()
	return passiveBattleWithStrategies(t, DefaultStrategies(), ids...)
}

// passiveBattleWithStrategies 用指定的效果处理器运行同一组战斗输入。
func passiveBattleWithStrategies(t *testing.T, strategies engine.Strategies, ids ...int32) *engine.Battle {
	t.Helper()
	charges, synergies, err := NewDefault().buildRolePassives(&pb.Role{RoleId: "hero", PassiveIds: ids})
	if err != nil {
		t.Fatal(err)
	}
	basic := engine.SkillConfig{ID: "basic", TargetRule: pb.TargetRule_TARGET_RULE_ENEMY_SINGLE,
		Effects: []engine.EffectConfig{{Kind: pb.EffectType_EFFECT_TYPE_DAMAGE, CoefficientPermille: 1000}}}
	b, err := engine.NewBattle(engine.Setup{
		BattleID: "passives", Rules: engine.Rules{ATBThreshold: 10000}, Strategies: strategies,
		Units: []engine.UnitConfig{
			{InstanceID: "hero", Team: pb.BattleTeam_BATTLE_TEAM_ATTACKER, MaxHP: 10000, Attack: 110, Defense: 10, Speed: 100,
				BasicSkill: basic, PassiveCharges: charges, PassiveSynergies: synergies},
			{InstanceID: "front", Team: pb.BattleTeam_BATTLE_TEAM_DEFENDER, Position: 1, MaxHP: 10000, Attack: 200, Defense: 10, Speed: 100, BasicSkill: basic},
			{InstanceID: "back", Team: pb.BattleTeam_BATTLE_TEAM_DEFENDER, Position: 2, MaxHP: 10000, Defense: 10, Speed: 100, BasicSkill: basic},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

type passiveEvent struct {
	kind     pb.EffectType
	target   string
	amount   int64
	status   string
	duration int64
}

// checkPassiveHit 指定后排为普攻目标，按发生顺序核对本次普攻和所有衍生效果。
func checkPassiveHit(t *testing.T, b *engine.Battle, seq uint64, base int64, extra ...passiveEvent) {
	t.Helper()
	b.AdvanceClock(int64(seq-1) * 100)
	ack := b.ApplyInput(&pb.BattleInputReq{
		BattleId: b.ID(), UnitId: "hero", SkillId: "basic", TargetId: "back", Sequence: seq,
	}, pb.BattleTeam_BATTLE_TEAM_ATTACKER)
	if ack.GetCode() != pb_common.ErrCode_OK {
		t.Fatal(ack)
	}
	var got []passiveEvent
	for _, e := range b.Flush() {
		switch e.GetType() {
		case pb.BattleEventType_BATTLE_EVENT_TYPE_DAMAGE, pb.BattleEventType_BATTLE_EVENT_TYPE_HEAL:
			delta := e.GetHpBefore() - e.GetHpAfter()
			if e.GetType() == pb.BattleEventType_BATTLE_EVENT_TYPE_HEAL {
				delta = -delta
			}
			if e.GetAmount() != delta {
				t.Fatalf("事件数值与生命变化不符，实际 %v", e)
			}
			got = append(got, passiveEvent{kind: e.GetEffectType(), target: e.GetTargetId(), amount: e.GetAmount()})
		case pb.BattleEventType_BATTLE_EVENT_TYPE_STATUS_APPLIED:
			got = append(got, passiveEvent{kind: e.GetEffectType(), target: e.GetTargetId(), status: e.GetStatusId(), duration: e.GetStatusExpireMs() - e.GetElapsedMs()})
		case pb.BattleEventType_BATTLE_EVENT_TYPE_ACTION_CANCELLED:
			t.Fatal(e)
		}
	}
	want := append([]passiveEvent{{kind: pb.EffectType_EFFECT_TYPE_DAMAGE, target: "back", amount: base}}, extra...)
	if !slices.Equal(got, want) {
		t.Fatalf("第 %d 击效果或顺序不符，实际 %+v，预期 %+v", seq, got, want)
	}
}

// TestCompiledPassiveEffects 验证被动从配置编译到默认引擎结算的伤害、治疗和状态顺序。
func TestCompiledPassiveEffects(t *testing.T) {
	installPassiveEffects(t)
	const (
		ice     = pb.EffectType_EFFECT_TYPE_ICE_BURST
		thunder = pb.EffectType_EFFECT_TYPE_THUNDER
		status  = pb.EffectType_EFFECT_TYPE_APPLY_STATUS
	)
	t.Run("凝霜碎冰冰锥玄冰甲", func(t *testing.T) {
		b := newPassiveEffectBattle(t, 1001, 1003, 1004, 1005, 1006)
		// 先让角色受伤，避免满血时治疗量被截为零。
		if ack := b.ApplyInput(&pb.BattleInputReq{BattleId: b.ID(), UnitId: "front", SkillId: "basic", Sequence: 1}, pb.BattleTeam_BATTLE_TEAM_DEFENDER); ack.GetCode() != pb_common.ErrCode_OK {
			t.Fatal(ack)
		}
		b.Flush()
		// 首轮冰爆后才挂减速，第二轮碎冰才对已减速的目标增伤。
		for i, amount := range []int64{150, 230} {
			start := uint64(i*3 + 1)
			checkPassiveHit(t, b, start, 100)
			checkPassiveHit(t, b, start+1, 100)
			checkPassiveHit(t, b, start+2, 100,
				passiveEvent{ice, "front", amount, "", 0}, passiveEvent{ice, "back", amount, "", 0},
				passiveEvent{status, "front", 0, "10", 2000}, passiveEvent{status, "back", 0, "10", 2000},
				passiveEvent{ice, "front", 120, "", 0}, passiveEvent{pb.EffectType_EFFECT_TYPE_HEAL, "hero", 55, "", 0},
				passiveEvent{status, "hero", 0, "20", 3000})
		}
		if c := b.Controls(); c[0].GetDefense() != 22 || c[1].GetSpeed() != 88 || c[2].GetSpeed() != 88 {
			t.Fatalf("玄冰甲与凝霜应刷新而不叠加，实际 %v", c)
		}
	})
	t.Run("疾雷感电九霄劫雷殛", func(t *testing.T) {
		b := newPassiveEffectBattle(t, 1002, 1007, 1008, 1009, 1010)
		// 疾雷与感电将攻防差从 100 提至 120，九霄劫只强化偶数次天雷。
		base := int64(100)
		for i, amount := range []int64{150, 360, 180} {
			start := uint64(i*3 + 1)
			checkPassiveHit(t, b, start, base)
			checkPassiveHit(t, b, start+1, base)
			checkPassiveHit(t, b, start+2, base,
				passiveEvent{thunder, "front", amount, "", 0}, passiveEvent{thunder, "back", amount, "", 0},
				passiveEvent{status, "hero", 0, "5", 3000},
				passiveEvent{status, "front", 0, "15", 2000}, passiveEvent{status, "back", 0, "15", 2000},
				passiveEvent{status, "front", 0, "2", 2000})
			base = 120
		}
		if c := b.Controls(); c[0].GetAttack() != 122 || c[0].GetSpeed() != 112 || c[1].GetDefense() != 2 || c[2].GetDefense() != 2 {
			t.Fatalf("疾雷与感电属性不符，实际 %v", c)
		}
	})
	t.Run("霜雷引与劫霜鸣", func(t *testing.T) {
		b := newPassiveEffectBattle(t, 1001, 1002, 1011, 1012)
		checkPassiveHit(t, b, 1, 100)
		// 第三击天雷为冰爆补一点，第五击冰爆反充天雷，当次共鸣只结算一次。
		for _, seq := range []uint64{3, 5} {
			checkPassiveHit(t, b, seq-1, 100)
			checkPassiveHit(t, b, seq, 100,
				passiveEvent{ice, "front", 150, "", 0}, passiveEvent{ice, "back", 150, "", 0},
				passiveEvent{thunder, "front", 150, "", 0}, passiveEvent{thunder, "back", 150, "", 0},
				passiveEvent{pb.EffectType_EFFECT_TYPE_DAMAGE, "front", 180, "", 0}, passiveEvent{pb.EffectType_EFFECT_TYPE_DAMAGE, "back", 180, "", 0},
				passiveEvent{status, "front", 0, "1", 2000}, passiveEvent{status, "back", 0, "1", 2000})
		}
	})
}

// TestIndependentPassiveHandlers 验证冰锥和劫霜鸣沿用原战报类型，但分别独立结算和应用伤害。
func TestIndependentPassiveHandlers(t *testing.T) {
	installPassiveEffects(t)
	const (
		normal  = pb.EffectType_EFFECT_TYPE_DAMAGE
		ice     = pb.EffectType_EFFECT_TYPE_ICE_BURST
		thunder = pb.EffectType_EFFECT_TYPE_THUNDER
		status  = pb.EffectType_EFFECT_TYPE_APPLY_STATUS
	)
	effects := skilleffect.Default()
	var resolved, applied []pb.EffectType
	for kind, amount := range map[pb.EffectType]int64{normal: 11, ice: 22} {
		original := effects[kind]
		effects[kind] = skilleffect.HandlerFuncs{
			ResolveFunc: func(engine.EffectContext) (engine.EffectResolution, error) {
				resolved = append(resolved, kind)
				return engine.EffectResolution{Kind: kind, Amount: amount}, nil
			},
			ApplyFunc: func(ctx engine.EffectApplyContext, result engine.EffectResolution) error {
				applied = append(applied, kind)
				return original.Apply(ctx, result)
			},
		}
	}
	strategies := NewDefault().WithStrategies(engine.Strategies{Effects: effects}).strategies
	b := passiveBattleWithStrategies(t, strategies, 1001, 1002, 1005, 1012)
	checkPassiveHit(t, b, 1, 11)
	checkPassiveHit(t, b, 2, 11)
	checkPassiveHit(t, b, 3, 11,
		passiveEvent{ice, "front", 22, "", 0}, passiveEvent{ice, "back", 22, "", 0},
		passiveEvent{ice, "front", 120, "", 0},
		passiveEvent{thunder, "front", 150, "", 0}, passiveEvent{thunder, "back", 150, "", 0},
		passiveEvent{normal, "front", 180, "", 0}, passiveEvent{normal, "back", 180, "", 0},
		passiveEvent{status, "front", 0, "1", 2000}, passiveEvent{status, "back", 0, "1", 2000})
	want := []pb.EffectType{normal, normal, normal, ice, ice}
	if !slices.Equal(resolved, want) || !slices.Equal(applied, want) {
		t.Fatalf("普通伤害和冰爆处理器的调用顺序不符，Resolve %v，Apply %v，预期 %v", resolved, applied, want)
	}
	if units := b.UnitResults(); units[1].GetHp() != 10000-22-120-150-180 || units[2].GetHp() != 10000-3*11-22-150-180 {
		t.Fatalf("前后排生命值与伤害事件不符，实际 %v", units)
	}
}

// TestUnregisteredPassive 验证有效配置若缺少独立处理器会在编译阶段报错。
func TestUnregisteredPassive(t *testing.T) {
	installPassiveEffects(t)
	rows := glconf.GetAllBattlePassiveCfg()
	extra := &glconf.BattlePassiveCfg{
		CfgID: 1999, TriggerMode: glconf.PassiveTriggerModify, SourcePassiveIDs: []int32{1001},
		TriggerEveryN: 1, BonusDamagePermille: 800,
	}
	if err := glconf.SetBattlePassiveCfgForTest(append(rows, extra)); err != nil {
		t.Fatal(err)
	}
	if glconf.GetValidBattlePassive(extra.CfgID) == nil {
		t.Fatal("测试被动未通过基础配置校验")
	}
	_, _, err := NewDefault().buildRolePassives(&pb.Role{RoleId: "hero", PassiveIds: []int32{1001, extra.CfgID}})
	if err == nil {
		t.Fatal("未注册的被动不应编译成功")
	}
}
