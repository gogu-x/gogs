package engine

import (
	"slices"
	"strings"
	"testing"

	"github.com/gogu-x/gogs/battle/battle/internal/skill"
	"github.com/gogu-x/gogs/def"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
)

type testContextAction func(skill.Context)

func (testContextAction) SelfTargeted() bool { return true }
func (testContextAction) Check(skill.EventType, pb.TargetRule, *skill.ActionConfig) error {
	return nil
}
func (fn testContextAction) Apply(c skill.Context, _ skill.Unit) { fn(c) }

// TestPhaseHandlerRequired 验证任一被动缺少触发条件或效果处理器时拒绝开战。
func TestPhaseHandlerRequired(t *testing.T) {
	for _, missing := range []string{"Match", "Trigger"} {
		t.Run(missing, func(t *testing.T) {
			setup := jadeTestSetup(t, def.PassiveBreakLine)
			handler := &setup.Units[0].Skills.Triggered()[0].Triggers[0]
			if missing == "Match" {
				handler.Phase.Match = nil
			} else {
				handler.Steps[0].Action = nil
			}
			if _, err := NewBattle(setup); err == nil || !strings.Contains(err.Error(), "unit.phase") {
				t.Fatalf("缺少 %s 应返回被动配置错误，实际 %v", missing, err)
			}
		})
	}
}

// TestPhaseHandlerDispatch 验证主被动和联动被动独立判定，联动返回时保留修改值并恢复主被动参数。
func TestPhaseHandlerDispatch(t *testing.T) {
	for _, tc := range []struct {
		name         string
		main, branch bool
		calls        []string
		damage       int64
	}{
		{"主被动未触发", false, false, []string{"判定破阵"}, 0},
		{"联动未触发", true, false, []string{"判定破阵", "执行破阵", "判定裂甲", "恢复破阵"}, 10},
		{"联动成功", true, true, []string{"判定破阵", "执行破阵", "判定裂甲", "执行裂甲", "提交裂甲", "恢复破阵"}, 15},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setup := jadeTestSetup(t, def.PassiveBreakLine, def.PassiveRend)
			passives := setup.Units[0].Skills.Triggered()
			var calls []string
			record := func(c skill.Context, id int32, step string) {
				t.Helper()
				calls = append(calls, step)
				var source int32
				if id == def.PassiveRend {
					source = def.PassiveBreakLine
				}
				if c.GetSourceID() != source {
					t.Fatalf("%s 来源技能 %d，预期 %d", step, c.GetSourceID(), source)
				}
				expected := passives[0].Triggers[0].Steps[0].Config
				if id == def.PassiveRend {
					expected = passives[1].Triggers[0].Steps[0].Config
				}
				if strings.HasPrefix(step, "判定") {
					expected = nil
				}
				if c.SkillID() != id || c.ActionCfg() != expected {
					t.Fatalf("%s 应使用被动 %d 的参数，实际编号 %d，参数 %v", step, id, c.SkillID(), c.ActionCfg())
				}
			}
			// 仅替换本场破阵和裂甲的回调，改用固定伤害观察联动结果和战报来源。
			passives[0].Triggers[0].Phase.Match = func(c skill.Context) bool {
				record(c, def.PassiveBreakLine, "判定破阵")
				return tc.main
			}
			passives[0].Triggers[0].Steps[0].Action = testContextAction(func(c skill.Context) {
				record(c, def.PassiveBreakLine, "执行破阵")
				c.SetAmount(10)
				if c.Linked(skill.EventBeforeEffect) != def.PassiveRend || c.Linked(skill.EventAfterEffect) != 0 {
					t.Fatal("联动技能应按事件和当前技能筛选")
				}
				var want int32
				if tc.branch {
					want = def.PassiveRend
				}
				if got := c.Emit(skill.EventBeforeEffect); got != want {
					t.Fatalf("裂甲触发结果 %d，预期 %d", got, want)
				}
				record(c, def.PassiveBreakLine, "恢复破阵")
				c.Hurt(c.TargetUnit(), c.GetAmount())
			})
			passives[0].Triggers[0].Phase.OnApplied = func(skill.Context) {
				t.Fatal("裂甲的成功标记不应触发破阵的提交回调")
			}
			passives[1].Triggers[0].Phase.Match = func(c skill.Context) bool {
				record(c, def.PassiveRend, "判定裂甲")
				return tc.branch
			}
			passives[1].Triggers[0].Steps[0].Action = testContextAction(func(c skill.Context) {
				record(c, def.PassiveRend, "执行裂甲")
				c.SetAmount(c.GetAmount() + 5)
				c.SetApplied(true)
			})
			passives[1].Triggers[0].Phase.OnApplied = func(c skill.Context) {
				record(c, def.PassiveRend, "提交裂甲")
			}
			events := eventAction(t, startEventBattle(t, setup), 0, "hero", "basic")
			if !slices.Equal(calls, tc.calls) {
				t.Fatalf("回调顺序 %v，预期 %v", calls, tc.calls)
			}
			if amount := jadeEventAmount(events, def.PassiveBreakLine); amount != tc.damage {
				t.Fatalf("破阵伤害 %d，预期 %d", amount, tc.damage)
			}
		})
	}
}

// TestPhasePriority 验证同一时点先按优先级、再按携带顺序派发，平级订阅各自保留原始伤害。
func TestPhasePriority(t *testing.T) {
	for _, tc := range []struct {
		name string
		tie  bool
		want []int32
	}{
		{"配置优先级", false, []int32{def.PassiveDoubleEdge, def.PassiveBreakLine}},
		{"同级按携带顺序", true, []int32{def.PassiveBreakLine, def.PassiveDoubleEdge}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setup := jadeTestSetup(t, def.PassiveBreakLine, def.PassiveDoubleEdge)
			var got []int32
			for _, equipped := range setup.Units[0].Skills.Triggered() {
				for i := range equipped.Triggers {
					rule := &equipped.Triggers[i]
					if rule.Event != skill.EventBasicHit {
						continue
					}
					if tc.tie {
						rule.Priority = 100
					}
					rule.Phase.Match = func(skill.Context) bool { return true }
					rule.Steps[0].Action = testContextAction(func(c skill.Context) {
						got = append(got, c.SkillID())
						if c.GetAmount() != 100 {
							t.Fatalf("技能 %d 收到被其他订阅改写的伤害 %d", c.SkillID(), c.GetAmount())
						}
						c.SetAmount(0)
					})
				}
			}
			eventAction(t, startEventBattle(t, setup), 0, "hero", "basic")
			if !slices.Equal(got, tc.want) {
				t.Fatalf("处理顺序 %v，预期 %v", got, tc.want)
			}
		})
	}
}

// TestPhaseBasicOrder 验证联动不能自行触发，同一普攻先结算破阵减防再计算合刃追击。
func TestPhaseBasicOrder(t *testing.T) {
	t.Run("仅携带裂甲和开路", func(t *testing.T) {
		setup := jadeTestSetup(t, def.PassiveRend, def.PassiveClearPath)
		jadeMoreEnemies(&setup)
		b := startEventBattle(t, setup)
		for i := int64(0); i < 4; i++ {
			eventAction(t, b, i*100, "hero", "basic")
		}
		for _, unit := range b.Controls()[1:] {
			if unit.GetDefense() != 20 {
				t.Fatalf("缺少破阵时分支不能单独减防 %v", unit)
			}
		}
	})
	t.Run("同次命中触发破阵和合刃", func(t *testing.T) {
		// 故意倒序携带，执行时机仍由普攻结算阶段决定。
		setup := jadeTestSetup(t, def.PassivePartnerShot, def.PassiveClearPath, def.PassiveRend, def.PassiveBreakLine)
		jadeMoreEnemies(&setup)
		jadeTeammate(t, &setup)
		b := startEventBattle(t, setup)
		for i := int64(0); i < 3; i++ {
			if e := eventAction(t, b, i*100, "hero", "basic"); jadeEventAmount(e, def.PassivePartnerShot) != 0 {
				t.Fatal("还有存活队友时不能靠自己的三次普攻触发合刃")
			}
		}
		eventAction(t, b, 300, "ally", "basic")
		events := eventAction(t, b, 400, "hero", "basic")
		// 攻击为 120，裂甲将防御从 20 降至 6，合刃按攻防差的 80% 向下取整。
		if got := jadeEventAmount(events, def.PassivePartnerShot); got != 91 {
			t.Fatalf("合刃伤害 %d，预期 91", got)
		}
		for i, want := range []int64{6, 6, 6, 20} {
			if got := b.Controls()[i+1].GetDefense(); got != want {
				t.Fatalf("敌方第 %d 人防御 %d，预期 %d", i+1, got, want)
			}
		}
		b.AdvanceClock(2400)
		for _, unit := range b.Controls()[1:5] {
			if unit.GetDefense() != 20 {
				t.Fatal("裂甲替换持续时间后，主目标和开路目标均应在两秒后恢复防御")
			}
		}
	})
}
