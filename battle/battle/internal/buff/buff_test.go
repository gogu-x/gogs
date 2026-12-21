package buff_test

import (
	"testing"

	"github.com/gogu-x/gogs/battle/battle/internal/buff"
	"github.com/gogu-x/gogs/glconf"
)

func TestCompileAndRunChargeBuff(t *testing.T) {
	cfg, behavior, err := buff.Compile(&glconf.BattleBuffCfg{
		CfgID:        1020,
		Name:         "剑气",
		BehaviorType: int32(buff.BuffCharge),
		MaxStacks:    3,
		StackPolicy:  int32(buff.StackConsumeOnFull),
		ParamKeys:    "gain",
		Params:       []int32{1},
	})
	if err != nil {
		t.Fatalf("编译自定义积攒 Buff 失败: %v", err)
	}
	inst, err := buff.NewInstance(cfg, behavior)
	if err != nil {
		t.Fatal(err)
	}
	hook, ok := inst.Behavior.(buff.ChargeHook)
	if !ok {
		t.Fatal("BuffCharge 必须实现 ChargeHook")
	}
	if hook.AddHits(inst.State, 2) {
		t.Fatal("2/3 不应满层")
	}
	if cur, max := hook.Progress(inst.State); cur != 2 || max != 3 {
		t.Fatalf("进度 %d/%d，预期 2/3", cur, max)
	}
	if !hook.AddExternal(inst.State, 1, 0, nil) {
		t.Fatal("外部补充 1 层应产生增量")
	}
	if cur, _ := hook.Progress(inst.State); cur != 3 {
		t.Fatalf("满层进度 %d，预期 3", cur)
	}
	hook.Consume(inst.State)
	if cur, _ := hook.Progress(inst.State); cur != 0 {
		t.Fatalf("消耗后进度 %d，预期 0", cur)
	}
}

func TestInvalidBuffConfig(t *testing.T) {
	for _, tc := range []struct {
		name string
		row  *glconf.BattleBuffCfg
	}{
		{"未知行为类型", &glconf.BattleBuffCfg{CfgID: 1020, BehaviorType: 99, MaxStacks: 2, StackPolicy: 1, ParamKeys: "gain", Params: []int32{1}}},
		{"缺少gain", &glconf.BattleBuffCfg{CfgID: 1020, BehaviorType: 1, MaxStacks: 2, StackPolicy: 1}},
		{"gain非正", &glconf.BattleBuffCfg{CfgID: 1020, BehaviorType: 1, MaxStacks: 2, StackPolicy: 1, ParamKeys: "gain", Params: []int32{0}}},
		{"策略错误", &glconf.BattleBuffCfg{CfgID: 1020, BehaviorType: 1, MaxStacks: 2, StackPolicy: 2, ParamKeys: "gain", Params: []int32{1}}},
		{"阈值非正", &glconf.BattleBuffCfg{CfgID: 1020, BehaviorType: 1, MaxStacks: 0, StackPolicy: 1, ParamKeys: "gain", Params: []int32{1}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, _, err := buff.Compile(tc.row); err == nil {
				t.Fatalf("非法 Buff 配置 %s 被接受", tc.name)
			}
		})
	}
}
