package core

import (
	"testing"
	"time"

	"github.com/gogu-x/gogs/ipb"
	"github.com/gogu-x/gogs/pb/sspb"
	"github.com/gogu-x/tree"
)

// TestMissingGM 不允许因查询创建新角色，保留同期的普通业务。
func TestMissingGM(t *testing.T) {
	for _, other := range []bool{false, true} {
		req := tree.NewRequest(nil, tree.PID{}, nil, nil)
		actor := &PlayerActor{pending: []any{ipb.WrapWithReply(&sspb.GMCommand{Line: "player.info"}, req)}}
		if other {
			actor.pending = append(actor.pending, "other")
		}
		if actor.rejectMissingGM() == other || (len(actor.pending) > 0) != other {
			t.Fatal("unexpected pending state")
		}
		v, err := req.AwaitTimeout(time.Second)
		if err != nil || v.(*sspb.GMExecuteAck).GetCode() != "player_not_found" {
			t.Fatal(v, err)
		}
	}
}
