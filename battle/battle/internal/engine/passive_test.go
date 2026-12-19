package engine_test

import (
	"slices"
	"testing"

	"github.com/gogu-x/gogs/battle/battle/internal/battleconfig"
	"github.com/gogu-x/gogs/battle/battle/internal/engine"
	"github.com/gogu-x/gogs/battle/battle/internal/skilleffect"
	"github.com/gogu-x/gogs/battle/battle/internal/trigger"
	"github.com/gogu-x/gogs/battle/battle/internal/trigger/charge"
	"github.com/gogu-x/gogs/battle/battle/internal/trigger/event"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
)

// newPassiveTestBattle 组装使用真实效果处理器的双单位战斗，允许单独指定核心触发阈值。
func newPassiveTestBattle(t *testing.T, iceThreshold, thunderThreshold int64, synergies ...engine.PassiveConfig) *engine.Battle {
	t.Helper()
	basic := engine.SkillConfig{ID: "basic", TargetRule: pb.TargetRule_TARGET_RULE_ENEMY_SINGLE,
		Effects: []engine.EffectConfig{{Kind: pb.EffectType_EFFECT_TYPE_DAMAGE, CoefficientPermille: 1000}}}
	hero := engine.UnitConfig{InstanceID: "hero", Team: pb.BattleTeam_BATTLE_TEAM_ATTACKER, MaxHP: 10000, Attack: 100, Speed: 100, BasicSkill: basic}
	boss := engine.UnitConfig{InstanceID: "boss", Team: pb.BattleTeam_BATTLE_TEAM_DEFENDER, MaxHP: 50000, Attack: 1000, Speed: 50, BasicSkill: basic}
	for i, threshold := range []int64{iceThreshold, thunderThreshold} {
		if threshold == 0 {
			continue
		}
		kind := []pb.EffectType{pb.EffectType_EFFECT_TYPE_ICE_BURST, pb.EffectType_EFFECT_TYPE_THUNDER}[i]
		hero.PassiveCharges = append(hero.PassiveCharges, engine.ChargeEffectConfig{
			PassiveID: 1001 + int32(i), Kind: kind, Condition: charge.Rule{Threshold: threshold, Gain: 1, Trigger: true}, TargetRule: pb.TargetRule_TARGET_RULE_ENEMY_ALL,
			TriggerEffect: engine.EffectConfig{Kind: kind, CoefficientPermille: 1500},
		})
	}
	for i, cfg := range synergies {
		handler, ok := skilleffect.Passive(cfg.ID)
		if !ok {
			t.Fatalf("被动 %d 未注册", cfg.ID)
		}
		synergies[i].Handler = handler
	}
	hero.PassiveSynergies = synergies
	b, err := engine.NewBattle(engine.Setup{BattleID: "passive", Rules: engine.Rules{ATBThreshold: 10000}, Units: []engine.UnitConfig{hero, boss}, Strategies: battleconfig.DefaultStrategies()})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// passiveHit 提交普攻，并返回按事件顺序记录的各段伤害。
func passiveHit(t *testing.T, b *engine.Battle, now int64, seq uint64) []int64 {
	t.Helper()
	b.AdvanceClock(now)
	ack := b.ApplyInput(&pb.BattleInputReq{BattleId: b.ID(), UnitId: "hero", Sequence: seq, SkillId: "basic"}, pb.BattleTeam_BATTLE_TEAM_ATTACKER)
	if ack.GetCode() != pb_common.ErrCode_OK {
		t.Fatal(ack)
	}
	var result []int64
	for _, event := range b.Flush() {
		if event.GetType() == pb.BattleEventType_BATTLE_EVENT_TYPE_DAMAGE {
			result = append(result, event.GetAmount())
		}
	}
	return result
}

// TestPassiveIceSynergies 验证先结算冰爆再减速，碎冰仅在减速有效时增伤，玄冰甲回血加防。
func TestPassiveIceSynergies(t *testing.T) {
	slow := &engine.StatusConfig{ID: "10", Kind: pb.StatusType_STATUS_TYPE_ATTRIBUTE_MODIFIER, DurationMS: 2000, Modifier: engine.AttributeModifier{SpeedFlat: -12}}
	armor := &engine.StatusConfig{ID: "20", Kind: pb.StatusType_STATUS_TYPE_ATTRIBUTE_MODIFIER, DurationMS: 3000, Modifier: engine.AttributeModifier{DefenseFlat: 12}}
	b := newPassiveTestBattle(t, 1, 0,
		engine.PassiveConfig{ID: 1003, Condition: trigger.Rule{Event: event.Passive, Relation: event.Self, SourcePassiveIDs: []int32{1001}}, Status: slow, StatusTargetRule: pb.TargetRule_TARGET_RULE_ENEMY_ALL},
		engine.PassiveConfig{ID: 1004, Condition: trigger.Rule{Event: event.Passive, Relation: event.Self, SourcePassiveIDs: []int32{1001}, RequireTargetDebuff: true}, BonusDamagePermille: 800},
		engine.PassiveConfig{ID: 1006, Condition: trigger.Rule{Event: event.Passive, Relation: event.Self, SourcePassiveIDs: []int32{1001}}, TargetRule: pb.TargetRule_TARGET_RULE_SELF, HealCoefficientPermille: 500, Status: armor, StatusTargetRule: pb.TargetRule_TARGET_RULE_SELF})
	if ack := b.ApplyInput(&pb.BattleInputReq{BattleId: b.ID(), UnitId: "boss", SkillId: "basic", Sequence: 1}, pb.BattleTeam_BATTLE_TEAM_DEFENDER); ack.GetCode() != pb_common.ErrCode_OK {
		t.Fatal(ack)
	}
	b.Flush()
	if got := passiveHit(t, b, 0, 1); !slices.Equal(got, []int64{100, 150}) {
		t.Fatal(got)
	}
	if b.UnitResults()[0].GetHp() != 9050 || b.Controls()[0].GetDefense() != 12 || b.Controls()[1].GetSpeed() != 38 {
		t.Fatal(b.Controls(), b.UnitResults())
	}
	if got := passiveHit(t, b, 100, 2); !slices.Equal(got, []int64{100, 230}) {
		t.Fatal(got)
	}
	if got := passiveHit(t, b, 2100, 3); !slices.Equal(got, []int64{100, 150}) {
		t.Fatalf("减速到期后碎冰仍增伤 %v", got)
	}
}

// TestPassiveDualCoreSynergy 验证先结算的核心可在同次攻击中充满另一核心，反向补充的积攒值留给下一击。
func TestPassiveDualCoreSynergy(t *testing.T) {
	b := newPassiveTestBattle(t, 2, 3,
		engine.PassiveConfig{ID: 1011, Condition: trigger.Rule{Event: event.Passive, Relation: event.Self, SourcePassiveIDs: []int32{1001, 1002}}, BonusChargeGain: 1},
		engine.PassiveConfig{ID: 1012, Condition: trigger.Rule{Event: event.Passive, Relation: event.Self, SourcePassiveIDs: []int32{1001, 1002}, ComboWindowMS: 3000}, DamageCoefficientPermille: 1800, TargetRule: pb.TargetRule_TARGET_RULE_ENEMY_ALL,
			Status: &engine.StatusConfig{ID: "1", Kind: pb.StatusType_STATUS_TYPE_STUN, DurationMS: 2000}, StatusTargetRule: pb.TargetRule_TARGET_RULE_ENEMY_ALL})
	if got := passiveHit(t, b, 1000, 1); !slices.Equal(got, []int64{100}) {
		t.Fatal(got)
	}
	if got := passiveHit(t, b, 2000, 2); !slices.Equal(got, []int64{100, 150, 150, 180}) {
		t.Fatal(got)
	}
	if statuses := b.StatusSnapshot(); len(statuses) != 1 || statuses[0].GetStatusId() != "1" || statuses[0].GetUnitId() != "boss" {
		t.Fatal(statuses)
	}
	if got := passiveHit(t, b, 3000, 3); !slices.Equal(got, []int64{100, 150}) {
		t.Fatalf("反向充能或共鸣消耗异常 %v", got)
	}
}

// TestPassiveComboWindow 验证恰好三秒仍可共鸣，超过一毫秒则不能共鸣。
func TestPassiveComboWindow(t *testing.T) {
	for _, tc := range []struct {
		at   int64
		want []int64
	}{{3100, []int64{100, 150, 180}}, {3101, []int64{100, 150}}} {
		b := newPassiveTestBattle(t, 2, 3, engine.PassiveConfig{ID: 1012, Condition: trigger.Rule{Event: event.Passive, Relation: event.Self, SourcePassiveIDs: []int32{1001, 1002}, ComboWindowMS: 3000}, DamageCoefficientPermille: 1800, TargetRule: pb.TargetRule_TARGET_RULE_ENEMY_ALL})
		passiveHit(t, b, 0, 1)
		passiveHit(t, b, 100, 2)
		if got := passiveHit(t, b, tc.at, 3); !slices.Equal(got, tc.want) {
			t.Fatalf("时间 %d，实际 %v，期望 %v", tc.at, got, tc.want)
		}
	}
}
