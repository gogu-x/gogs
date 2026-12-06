package souljade

import (
	"crypto/rand"
	"fmt"
	"io"
	"math/big"

	"github.com/gogu-x/gogs/glconf"
)

// rollRefineAffix chooses one weighted candidate and rolls its configured value.
func rollRefineAffix(candidates []glconf.SoulJadeRefineCandidate, level *glconf.SoulJadeLevelCfg, source io.Reader) (*Affix, error) {
	var total int64
	for _, candidate := range candidates {
		total += candidate.GetWeight()
	}
	if total <= 0 {
		return nil, fmt.Errorf("invalid affix weight")
	}
	draw, err := rand.Int(source, big.NewInt(total))
	if err != nil {
		return nil, err
	}
	choice := draw.Int64()
	selected := 0
	for i, candidate := range candidates {
		if choice < candidate.GetWeight() {
			selected = i
			break
		}
		choice -= candidate.GetWeight()
	}
	candidate := candidates[selected]
	value := int32(0)
	if !candidate.GetEffect() {
		minimum, maximum := level.GetRefineMinPermille(), level.GetRefineMaxPermille()
		if minimum <= 0 || maximum < minimum {
			return nil, fmt.Errorf("invalid affix range")
		}
		roll, err := rand.Int(source, big.NewInt(int64(maximum)-int64(minimum)+1))
		if err != nil {
			return nil, err
		}
		value = minimum + int32(roll.Int64())
	}
	return &Affix{Attribute: candidate.GetID(), Permille: value}, nil
}
