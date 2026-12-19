package trigger

import (
	"testing"

	"github.com/gogu-x/gogs/battle/battle/internal/trigger/event"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
)

type rollCounter struct {
	calls int
	value int64
}

// Permille 记录本次判定的随机数消耗。
func (r *rollCounter) Permille() int64 {
	r.calls++
	return r.value
}

// TestTriggerProbability 验证来源与冷却先于概率判定，概率失败不占冷却，必定触发不消耗随机数。
func TestTriggerProbability(t *testing.T) {
	var state State
	owner := event.Unit{ID: "a", Team: pb.BattleTeam_BATTLE_TEAM_ATTACKER}
	enemy := event.Unit{ID: "b", Team: pb.BattleTeam_BATTLE_TEAM_DEFENDER}
	rule := Rule{Event: event.Heal, Relation: event.Enemy, ChancePermille: 300, CooldownMS: 500}
	ctx := event.Context{Kind: event.Heal, Source: enemy, Target: owner, Amount: 5}
	rng := &rollCounter{value: 300}

	// 敌人给持有者回血时，接受治疗的是自己，不满足“敌方回血”。
	if state.Match(1, rule, ctx, owner, 0, rng) {
		t.Fatal("自己回血不应触发")
	}
	// 关系不符合时应该在抽取概率前返回。
	if rng.calls != 0 {
		t.Fatal("关系不匹配时不应消耗随机数")
	}

	ctx.Target = enemy
	// 敌方实际回血，但抽到 300 时恰好等于配置值，不能触发。
	if state.Match(1, rule, ctx, owner, 0, rng) {
		t.Fatal("抽取值等于配置概率时不应触发")
	}
	// 这次概率判定只能抽取一次。
	if rng.calls != 1 {
		t.Fatalf("预期抽取 1 次，实际 %d 次", rng.calls)
	}

	rng.value = 299
	// 上次失败没有进入冷却，同一时刻抽到 299 应该触发。
	if !state.Match(1, rule, ctx, owner, 0, rng) {
		t.Fatal("抽取值小于配置概率时应触发")
	}
	// 距上次成功还差 1 毫秒才满 500 毫秒冷却。
	if state.Match(1, rule, ctx, owner, 499, rng) {
		t.Fatal("冷却结束前不应触发")
	}
	// 冷却期间的检查不应增加抽取次数。
	if rng.calls != 2 {
		t.Fatalf("预期累计抽取 2 次，实际 %d 次", rng.calls)
	}

	for _, chance := range []int32{0, 1000} {
		rule.ChancePermille = chance
		// 冷却到期后，默认概率和 1000‰ 都应直接通过。
		if !state.Match(1, rule, ctx, owner, 500+int64(chance), rng) {
			t.Fatalf("配置为 %d 时应必定触发", chance)
		}
		// 两种必定触发的配置都要保留随机数序列。
		if rng.calls != 2 {
			t.Fatal("必定触发不应消耗随机数")
		}
	}
}
