package cmd

import (
	"strings"
	"testing"

	"github.com/gogu-x/gogs/conf"
	"github.com/gogu-x/gogs/natsrpc"
	"github.com/gogu-x/gogs/pb/sspb"
)

// TestDisabledManagement 无效密钥不启动心跳，也不会依赖远程服务。
func TestDisabledManagement(t *testing.T) {
	prev := conf.GMT
	t.Cleanup(func() { conf.GMT = prev })
	for _, key := range []string{"", "invalid"} {
		conf.GMT.Secret = key
		a := New()
		a.OnInit(nil)
		if a.cancel != nil {
			t.Fatal("unexpected heartbeat")
		}
		a.OnStop(nil)
	}
}

// TestProjectSignature 验证跨项目和篡改请求被拒绝，回执仅对原请求有效。
func TestProjectSignature(t *testing.T) {
	id := natsrpc.GMIdentity{Project: "ONE", Secret: strings.Repeat("s", 32)}
	other := id
	other.Project = "TWO"
	req := &sspb.GMExecuteReq{Auth: &sspb.GMAuth{}, Server: 1, Command: &sspb.GMCommand{UID: 1, Line: "player.info"}}
	id.Sign(req, nil)
	if !id.Verify(req, nil) || other.Verify(req, nil) {
		t.Fatal("project mismatch")
	}
	reply := &sspb.GMExecuteAck{Auth: &sspb.GMAuth{}, Code: "ok"}
	id.Sign(reply, req.Auth.Signature)
	req.Command.Line = "other"
	if id.Verify(req, nil) {
		t.Fatal("changed command accepted")
	}
	id.Sign(req, nil)
	if id.Verify(reply, req.Auth.Signature) {
		t.Fatal("unrelated reply accepted")
	}
}
