package itest

import (
	"testing"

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
