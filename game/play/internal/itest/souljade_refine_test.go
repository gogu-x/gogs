package itest

import (
	"bytes"
	"errors"
	"testing"

	"github.com/gogu-x/gogs/game/play/internal/player/souljade"
	"github.com/gogu-x/gogs/glconf"
)

// failedRandom 模拟随机源读取失败。
type failedRandom struct{}

// Read 始终返回读取失败。
func (failedRandom) Read([]byte) (int, error) { return 0, errors.New("random unavailable") }

// TestRollRefineAffixes 验证洗练抽取的基础属性和效果词条数值，以及随机源失败时返回错误。
func TestRollRefineAffixes(t *testing.T) {
	level := &glconf.SoulJadeLevelCfg{AffixCount: 2, RefineMinPermille: 7, RefineMaxPermille: 7}
	pool := []glconf.SoulJadeRefineCandidate{{ID: 1, Weight: 1}, {ID: 1001, Weight: 1, Effect: true}}
	for _, c := range pool {
		affix, err := souljade.RollRefineAffix([]glconf.SoulJadeRefineCandidate{c}, level, bytes.NewReader(make([]byte, 32)))
		if err != nil || affix.GetAttribute() != c.ID || (c.Effect && affix.GetPermille() != 0) || (!c.Effect && affix.GetPermille() != 7) {
			t.Fatalf("unexpected roll %v, %v", affix, err)
		}
	}
	if _, err := souljade.RollRefineAffix(pool, level, failedRandom{}); err == nil {
		t.Fatal("random failure was ignored")
	}
}
