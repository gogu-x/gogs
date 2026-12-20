package souljade

import (
	"bytes"
	"reflect"
	"slices"
	"testing"

	"github.com/gogu-x/gogs/game/play/internal/player/souljade"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
)

// TestSoulJadeAddLimits 验证新增位置只产生不同数值词条，抽取失败不修改原玉。
func TestSoulJadeAddLimits(t *testing.T) {
	p := newJadePlayer(t)
	mgr := p.GetSoulJadeMgr()
	mgr.AddItem(&souljade.Item{ID: "b", ConfigID: 5001, Level: 15, Affixes: []*souljade.Affix{
		{Attribute: 202, Permille: 40}, {Attribute: 402, Permille: 40}, {Attribute: 502, Permille: 40},
	}})
	pool := BuildData(p).GetItems()[0].GetRefineAttributes()
	if !slices.Equal(pool, []int32{202, 302, 402, 502, 602, 702, 802, 902}) {
		t.Fatalf("洗练列表应仅包含八种数值词条 %v", pool)
	}
	item := mgr.Item("b")
	for _, c := range refinePool(item, 3) {
		if slices.Contains([]int32{202, 402, 502}, c.GetID()) {
			t.Fatalf("第四格应仅可追加未持有的属性 %v", c)
		}
	}
	before := item.DeepCopy()
	for _, draw := range [][]byte{nil, {3}, {3, 0}} {
		if _, code := rollRefinement(item, bytes.NewReader(draw)); code != pb_common.ErrCode_AFFIX_GENERATION_FAILED || !reflect.DeepEqual(before, item) {
			t.Fatalf("位置、候选或属性数值抽取失败时不应改变魂玉 %v", code)
		}
	}
	affixes, code := rollRefinement(item, bytes.NewReader([]byte{3, 0, 0}))
	if code != pb_common.ErrCode_OK || len(affixes) != 4 || !reflect.DeepEqual(affixes[:3], before.GetAffixes()) ||
		affixes[3].GetPermille() != 38 || affixes[3].GetAttribute() != 302 {
		t.Fatalf("抽到追加位置时应在末尾增加一条合法属性 %v %v", code, affixes)
	}
	item.SetAffixes(affixes)
	if refineSlotCount(item) != 4 || len(refinePool(item, 4)) != 0 {
		t.Fatal("达到等级上限后不应再有追加位置")
	}
}
