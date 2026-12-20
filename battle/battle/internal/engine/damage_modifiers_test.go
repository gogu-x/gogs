package engine

import (
	"testing"

	"github.com/gogu-x/gogs/battle/battle/internal/trigger/event"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
)

// TestJadeExtraCount 验证一级不消耗随机数，额外概率严格按千分比边界判定。
func TestJadeExtraCount(t *testing.T) {
	const seed = 0
	rng := NewRNG(seed)
	first := rng.Permille()
	b := &Battle{rng: NewRNG(seed)}
	if b.extraCount(0) != 0 || b.rng.Permille() != first {
		t.Fatal("一级额外概率改变了随机序列")
	}
	b.rng = NewRNG(seed)
	if b.extraCount(int32(first)) != 0 {
		t.Fatal("随机值等于概率时不应额外触发")
	}
	b.rng = NewRNG(seed)
	if b.extraCount(int32(first+1)) != 1 {
		t.Fatal("随机值小于概率时应额外触发一次")
	}
}

// TestLifestealActualLoss 验证吸血只按对敌实际扣血计算，过滤护盾、自伤、过量伤害和死亡来源。
func TestLifestealActualLoss(t *testing.T) {
	for _, tc := range []struct {
		name                       string
		hp, shield, damage, healed int64
		self                       bool
	}{
		{"护盾全吸收", 10, 60, 50, 0, false},
		{"部分吸收向下取整", 10, 25, 50, 12, false},
		{"击杀溢出", 10, 0, 500, 50, false},
		{"治疗不超过上限", 98, 0, 20, 2, false},
		{"满血", 100, 0, 20, 0, false},
		{"来源阵亡", 0, 0, 20, 0, false},
		{"不吸自身伤害", 60, 0, 20, 0, true},
		{"小额向下取整", 10, 0, 1, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setup := testSetup()
			setup.Units[0].DamageModifiers.Lifesteal = 500
			b, err := NewBattle(setup)
			if err != nil {
				t.Fatal(err)
			}
			actor, target := b.units[0], b.units[1]
			actor.HP = tc.hp
			wantHP := tc.hp + tc.healed
			if tc.self {
				target = actor
				wantHP -= tc.damage
			}
			if tc.shield > 0 {
				b.jadeShield(target, target, jadeHeartGuard, tc.shield, 1000)
			}
			b.jadeHurt(actor, target, jadeSwordShadow, tc.damage, false, nil)
			var healed int64
			for _, e := range b.Flush() {
				if e.GetType() == pb.BattleEventType_BATTLE_EVENT_TYPE_HEAL {
					healed += e.GetAmount()
				}
			}
			if actor.HP != wantHP || healed != tc.healed {
				t.Fatalf("生命 %d 预期 %d，吸血 %d 预期 %d", actor.HP, wantHP, healed, tc.healed)
			}
		})
	}
}

// TestPeriodicBossDamageAndLifesteal 验证持续伤害和追加伤害享受首领加成，吸血触发的伤害不能递归吸血。
func TestPeriodicBossDamageAndLifesteal(t *testing.T) {
	setup := testSetup()
	setup.Units[0].DamageModifiers = DamageModifiers{Boss: 500, Lifesteal: 500}
	setup.Units[1].Boss = true
	setup.Strategies.Statuses = healthTestTicks{result: StatusTickResult{Damage: 20}}
	b, err := NewBattle(setup)
	if err != nil {
		t.Fatal(err)
	}
	actor, target := b.units[0], b.units[1]
	actor.HP = 10
	calls := 0
	b.OnHeal(func(ctx event.Context) {
		calls++
		if calls > 1 {
			t.Fatal("吸血重复触发伤害联动")
		}
		b.jadeHurt(actor, target, jadeSwordShadow, 10, false, nil)
	})
	b.applyPeriodicStatus(target, StatusInstance{SourceID: actor.Config.InstanceID, Config: StatusConfig{ID: "burn"}})
	if target.HP != 55 || actor.HP != 25 || calls != 1 {
		t.Fatalf("首领生命 %d，角色生命 %d，吸血次数 %d", target.HP, actor.HP, calls)
	}
}
