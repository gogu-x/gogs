package itest

import (
	"bytes"
	"errors"
	"testing"

	"github.com/gogu-x/gogs/game/play/internal/logic/souljade"
	"github.com/gogu-x/gogs/glconf"
)

// failedRandom 模拟随机源读取失败。
type failedRandom struct{}

// Read 始终返回读取失败。
func (failedRandom) Read([]byte) (int, error) { return 0, errors.New("random unavailable") }

// TestRollRefineAffixes 验证八种数值范围、合道倍率、禁用旧特效和随机源失败处理。
func TestRollRefineAffixes(t *testing.T) {
	level := &glconf.SoulJadeLevelCfg{AffixCount: 1, RefineMinPermille: 10, RefineMaxPermille: 18}
	for _, id := range []int32{202, 302, 402, 502, 602, 702, 802, 902} {
		pool := []glconf.SoulJadeRefineCandidate{{ID: id, Weight: 1}}
		for _, roll := range []byte{0, 8} {
			want := 10 + int32(roll)
			if id == 902 {
				want *= 10
			}
			affix, err := souljade.RollRefineAffix(pool, level, bytes.NewReader([]byte{roll}))
			if err != nil || affix.GetAttribute() != id || affix.GetPermille() != want {
				t.Fatalf("洗练 %d 期望千分比 %d，实际 %v %v", id, want, affix, err)
			}
		}
	}
	for _, c := range []glconf.SoulJadeRefineCandidate{{ID: 102, Weight: 1}, {ID: 1001, Weight: 1}, {ID: 2103, Weight: 1}} {
		if _, err := souljade.RollRefineAffix([]glconf.SoulJadeRefineCandidate{c}, level, bytes.NewReader(make([]byte, 32))); err == nil {
			t.Fatalf("洗练不应生成旧生命或特效词条 %d", c.ID)
		}
	}
	if _, err := souljade.RollRefineAffix([]glconf.SoulJadeRefineCandidate{{ID: 202, Weight: 1}}, level, failedRandom{}); err == nil {
		t.Fatal("随机源失败时应返回错误")
	}
}
