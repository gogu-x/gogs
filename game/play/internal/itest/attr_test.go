package itest

import (
	"testing"

	"github.com/gogu-x/gogs/game/play/internal/player/attr"
	"github.com/gogu-x/gogs/glconf"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
)

// 测试使用的属性词条编号，规则与 BuffCfg 一致：属性编号×100+数值类型。
const (
	buffHP             = 101 // 生命固定值。
	buffAttack         = 201 // 攻击固定值。
	buffAttackPermille = 202 // 攻击千分比。
	buffDefPermille    = 302 // 防御千分比。
)

// installBuffConfig 安装四种属性的固定值和千分比词条，并在测试结束时恢复原配置。
func installBuffConfig(t *testing.T) {
	t.Helper()
	previous := glconf.GetAllBuffCfg()
	t.Cleanup(func() { _ = glconf.SetBuffCfgForTest(previous) })
	var buffs []*glconf.BuffCfg
	for attribute := int32(1); attribute <= 4; attribute++ {
		buffs = append(buffs,
			&glconf.BuffCfg{CfgID: attribute*100 + glconf.BuffValueFlat, Attr: attribute, ValueType: glconf.BuffValueFlat},
			&glconf.BuffCfg{CfgID: attribute*100 + glconf.BuffValuePermille, Attr: attribute, ValueType: glconf.BuffValuePermille})
	}
	if err := glconf.SetBuffCfgForTest(buffs); err != nil {
		t.Fatal(err)
	}
}

// buffValues 把协议词条列表转换为 BuffCfg.id 到数值的映射，便于断言。
func buffValues(buffs []*pb_common.BuffValue) map[int32]int64 {
	result := make(map[int32]int64, len(buffs))
	for _, buff := range buffs {
		result[buff.GetBuffId()] = buff.GetValue()
	}
	return result
}

// TestAttrMgrReplacesAndRemovesBySource 验证同一来源整体替换旧词条，删除来源后词条从汇总中消失，不同模块分别汇总。
func TestAttrMgrReplacesAndRemovesBySource(t *testing.T) {
	m := attr.New()
	jade := attr.Source{Kind: attr.KindSoulJade, ID: "a"}
	m.Set(jade, map[int32]int64{buffAttackPermille: 5})
	m.Set(attr.Source{Kind: attr.KindTalent, ID: "1"}, map[int32]int64{buffAttackPermille: 8})
	m.Set(attr.Source{Kind: attr.KindEquipment, ID: "e"}, map[int32]int64{buffHP: 20, buffAttack: 0})

	if got := buffValues(m.Totals()); len(got) != 2 || got[buffAttackPermille] != 13 || got[buffHP] != 20 {
		t.Fatalf("汇总错误: %v", got)
	}
	// 魂玉 A 洗练后攻击词条变成防御词条，旧词条必须被替换掉
	m.Set(jade, map[int32]int64{buffDefPermille: 9})
	if got := buffValues(m.TotalsOf(attr.KindSoulJade)); len(got) != 1 || got[buffDefPermille] != 9 {
		t.Fatalf("洗练后魂玉词条未被替换: %v", got)
	}
	if got := buffValues(m.Totals()); got[buffAttackPermille] != 8 {
		t.Fatalf("洗练后旧攻击词条仍在汇总中: %v", got)
	}
	m.Remove(jade)
	m.RemoveKind(attr.KindTalent)
	if got := buffValues(m.Totals()); len(got) != 1 || got[buffHP] != 20 {
		t.Fatalf("删除来源后汇总错误: %v", got)
	}
	var empty *attr.Mgr
	if len(empty.Totals()) != 0 {
		t.Fatal("空管理器应返回空汇总")
	}
}
