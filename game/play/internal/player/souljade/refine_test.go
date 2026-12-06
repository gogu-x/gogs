package souljade

import (
	"bytes"
	"errors"
	"testing"

	"github.com/gogu-x/gogs/glconf"
)

type failedRandom struct{}

func (failedRandom) Read([]byte) (int, error) { return 0, errors.New("random unavailable") }

func TestRollRefineAffixes(t *testing.T) {
	level := &glconf.SoulJadeLevelCfg{AffixCount: 2, RefineMinPermille: 7, RefineMaxPermille: 7}
	pool := []glconf.SoulJadeRefineCandidate{{ID: 1, Weight: 1}, {ID: 1001, Weight: 1, Effect: true}}
	for _, c := range pool {
		affix, err := rollRefineAffix([]glconf.SoulJadeRefineCandidate{c}, level, bytes.NewReader(make([]byte, 32)))
		if err != nil || affix.GetAttribute() != c.ID || (c.Effect && affix.GetPermille() != 0) || (!c.Effect && affix.GetPermille() != 7) {
			t.Fatalf("unexpected roll %v, %v", affix, err)
		}
	}
	if _, err := rollRefineAffix(pool, level, failedRandom{}); err == nil {
		t.Fatal("random failure was ignored")
	}
}
