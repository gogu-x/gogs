package souljade

import (
	"reflect"
	"testing"

	"github.com/gogu-x/gogs/def"
	"github.com/gogu-x/gogs/game/play/internal/logic/task"
	"github.com/gogu-x/gogs/game/play/internal/player/souljade"
	"github.com/gogu-x/gogs/glconf"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
)

// TestSoulJadeImmediateRefinement 验证洗练直接生效，保留字段不阻止升级、扣料或任务结算。
func TestSoulJadeImmediateRefinement(t *testing.T) {
	p := newJadePlayer(t)
	previous := glconf.GetAllTaskCfg()
	t.Cleanup(func() { _ = glconf.SetTaskCfgForTest(previous) })
	if err := glconf.SetTaskCfgForTest([]*glconf.TaskCfg{
		{CfgID: 1, Category: task.CategoryMain, TaskType: int32(def.TaskRefineSoulJade), Target: 10},
	}); err != nil {
		t.Fatal(err)
	}
	mgr := p.GetSoulJadeMgr()
	for _, id := range []string{"a", "m"} {
		mgr.AddItem(&souljade.Item{
			ID: id, ConfigID: 5001, Level: 1,
			Affixes:          []*souljade.Affix{{Attribute: 202, Permille: 12}},
			PendingAttribute: 202, PendingMaterialID: "old", PendingAffix: &souljade.Affix{Attribute: 302, Permille: 15},
		})
	}
	view := BuildData(p).GetItems()[0]
	if view.GetPendingAffix() != nil || view.GetPendingAttribute() != 0 || view.GetPendingMaterialId() != "" {
		t.Fatalf("不应下发待确认字段 %v", view)
	}
	before := mgr.DeepCopy()
	for _, action := range []int32{1, 2, 3} {
		if RefineWithOptions(p, "a", "old", 202, RefineOptions{Action: action}) != pb_common.ErrCode_PARAM ||
			!reflect.DeepEqual(before, mgr) || p.Revision() != 0 {
			t.Fatalf("不应允许预览、确认或保留操作 %d", action)
		}
	}
	if Upgrade(p, "a") != pb_common.ErrCode_OK || Refine(p, "a", "m", 0) != pb_common.ErrCode_OK ||
		mgr.Item("m") != nil || len(mgr.Item("a").GetAffixes()) != 1 || !validItem(mgr.Item("a")) {
		t.Fatal("升级或随机洗练未直接结算")
	}
	if Refine(p, "a", "m", 0) != pb_common.ErrCode_ITEM_NOT_OWNED {
		t.Fatal("同一材料不能重复使用")
	}
	if tasks := task.BuildList(p, task.CategoryMain); len(tasks) != 1 || tasks[0].GetProgress() != 1 {
		t.Fatalf("洗练任务应仅推进一次 %v", tasks)
	}
}
