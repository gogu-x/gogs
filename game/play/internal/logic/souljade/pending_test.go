package souljade

import (
	"reflect"
	"slices"
	"testing"

	"github.com/gogu-x/gogs/def"
	"github.com/gogu-x/gogs/game/play/internal/logic/task"
	"github.com/gogu-x/gogs/game/play/internal/player"
	"github.com/gogu-x/gogs/game/play/internal/player/souljade"
	"github.com/gogu-x/gogs/glconf"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// pendingJadePlayer 准备一颗已支付材料、候选为组队特效的魂玉及另一颗尚未使用的材料。
func pendingJadePlayer(t *testing.T) *player.Player {
	t.Helper()
	p := newJadePlayer(t)
	previous := glconf.GetAllTaskCfg()
	t.Cleanup(func() { _ = glconf.SetTaskCfgForTest(previous) })
	if err := glconf.SetTaskCfgForTest([]*glconf.TaskCfg{
		{CfgID: 1, Category: task.CategoryMain, TaskType: int32(def.TaskRefineSoulJade), Target: 10},
	}); err != nil {
		t.Fatal(err)
	}
	mgr := p.GetSoulJadeMgr()
	mgr.AddItem(&souljade.Item{ID: "a", ConfigID: 5001, Level: 10, Affixes: []*souljade.Affix{
		{Attribute: 202, Permille: 30}, {Attribute: 1201}, {Attribute: 302, Permille: 30},
	}})
	for _, id := range []string{"m1", "m2"} {
		mgr.AddItem(&souljade.Item{ID: id, ConfigID: 5007, Level: 1, Affixes: []*souljade.Affix{{Attribute: 402, Permille: 12}}})
	}
	code := RefineWithOptions(p, "a", "m1", 302, RefineOptions{Pool: refineTeam, Action: refinePreview})
	if code != pb_common.ErrCode_OK || mgr.Item("m1") != nil || mgr.Item("m2") == nil {
		t.Fatalf("生成候选或材料消耗错误 %v", code)
	}
	if tasks := task.BuildList(p, task.CategoryMain); len(tasks) != 1 || tasks[0].GetProgress() != 1 {
		t.Fatalf("应仅推进一次洗练任务 %v", tasks)
	}
	return p
}

// TestPendingJadePersistence 验证待确认状态独立拷贝及 BSON 重读，确认前继续装备原词条，确认后仅新词条生效。
func TestPendingJadePersistence(t *testing.T) {
	p := pendingJadePlayer(t)
	if Change(p, 1, "a") != pb_common.ErrCode_OK {
		t.Fatal("应允许装备待确认的魂玉")
	}
	copy := p.DeepCopy()
	copy.GetSoulJadeMgr().Item("a").GetPendingAffix().SetAttribute(1003)
	raw, err := bson.Marshal(player.NewPersistenceModel(p).Clone(p))
	if err != nil {
		t.Fatal(err)
	}
	var restored player.Player
	if err := bson.Unmarshal(raw, &restored); err != nil {
		t.Fatal(err)
	}
	task.Open(&restored)
	view := BuildData(&restored).GetItems()[0]
	if view.GetPendingAttribute() != 302 || view.GetPendingMaterialId() != "m1" || view.GetPendingAffix().GetAttribute() != 2103 ||
		view.GetAffixes()[2].GetAttribute() != 302 || BattleBonuses(&restored).Buffs[302] != 30 {
		t.Fatalf("存档重读后候选或原属性错误 %v", view)
	}
	if code := RefineWithOptions(&restored, "a", "m1", 302, RefineOptions{Action: refineAccept}); code != pb_common.ErrCode_OK {
		t.Fatalf("重载后确认失败 %v", code)
	}
	if got := BattleBonuses(&restored); got.Buffs[302] != 0 || !slices.Equal(got.PassiveIDs, []int32{1101, 1201, 2103}) {
		t.Fatalf("确认后的生效词条错误 %+v", got)
	}
	view = BuildData(&restored).GetItems()[0]
	if view.GetPendingAffix() != nil || view.GetPendingAttribute() != 0 || view.GetPendingMaterialId() != "" ||
		task.BuildList(&restored, task.CategoryMain)[0].GetProgress() != 1 || restored.GetSoulJadeMgr().Item("m2") == nil {
		t.Fatalf("确认后候选未清除或重复结算 %v", view)
	}
}

// TestPendingJadeLocksAndKeep 验证等待期间禁止重复操作、保留不退款，旧确认请求无法覆盖下一轮候选。
func TestPendingJadeLocksAndKeep(t *testing.T) {
	p := pendingJadePlayer(t)
	mgr := p.GetSoulJadeMgr()
	before, revision := mgr.DeepCopy(), p.Revision()
	for _, result := range []pb_common.ErrCode{
		Upgrade(p, "a"),
		Refine(p, "m2", "a", 402),
		Refine(p, "a", "m2", 302),
		RefineWithOptions(p, "a", "", 1201, RefineOptions{BranchID: 1202}),
		RefineWithOptions(p, "a", "m2", 302, RefineOptions{Action: refinePreview}),
		RefineWithOptions(p, "a", "m2", 302, RefineOptions{Action: refineAccept}),
		RefineWithOptions(p, "a", "m1", 202, RefineOptions{Action: refineKeep}),
		RefineWithOptions(p, "a", "m1", 302, RefineOptions{Action: refineKeep, Pool: refineSolo}),
		RefineWithOptions(p, "a", "m1", 302, RefineOptions{Action: refineAccept, BranchID: 1202}),
		RefineWithOptions(p, "a", "", 302, RefineOptions{Action: refineAccept}),
		RefineWithOptions(p, "a", "m1", 302, RefineOptions{Action: 4}),
		RefineWithOptions(p, "m2", "m1", 402, RefineOptions{Action: refineAccept}),
	} {
		if result == pb_common.ErrCode_OK {
			t.Fatal("接受了不匹配的请求")
		}
	}
	if !reflect.DeepEqual(mgr, before) || p.Revision() != revision || p.GetAssetMgr().Get(2001) != 19 {
		t.Fatal("拒绝操作时改变了玩家存档")
	}
	keep := RefineOptions{Action: refineKeep}
	if RefineWithOptions(p, "a", "m1", 302, keep) != pb_common.ErrCode_OK ||
		RefineWithOptions(p, "a", "m1", 302, keep) == pb_common.ErrCode_OK ||
		mgr.Item("m1") != nil || mgr.Item("a").GetPendingAffix() != nil || !reflect.DeepEqual(before.Item("a").GetAffixes(), mgr.Item("a").GetAffixes()) ||
		task.BuildList(p, task.CategoryMain)[0].GetProgress() != 1 {
		t.Fatal("保留结果应清空候选，保留原属性，材料不返还且任务不重复计数")
	}
	if RefineWithOptions(p, "a", "m2", 302, RefineOptions{Action: refinePreview, Pool: refineSolo}) != pb_common.ErrCode_OK ||
		RefineWithOptions(p, "a", "m1", 302, keep) == pb_common.ErrCode_OK ||
		mgr.Item("a").GetPendingAffix().GetAttribute() != 1003 || task.BuildList(p, task.CategoryMain)[0].GetProgress() != 2 {
		t.Fatal("上一轮请求影响了新一轮洗练")
	}
}
