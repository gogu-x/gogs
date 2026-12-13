package natsrpc

import (
	"crypto/hmac"
	"crypto/sha256"
	"strings"
	"time"

	"github.com/gogu-x/gogs/pb/sspb"
	"google.golang.org/protobuf/proto"
)

// GMTModule 将独立管理进程限定在当前项目。
func GMTModule(project string) string { return "GMT." + strings.ToUpper(strings.TrimSpace(project)) }

// GMIdentity 保存项目认证信息，传输和回调仍由通用 RPC 处理。
type GMIdentity struct {
	Project string // 项目编号。
	Secret  string // 内部签名密钥。
}

type signedGM interface {
	proto.Message
	GetAuth() *sspb.GMAuth
}

// digest 对消息类型和完整业务字段签名，避免不同协议间复用认证信息。
func (id GMIdentity) digest(msg signedGM) []byte {
	copyMsg := proto.Clone(msg).(signedGM)
	copyMsg.GetAuth().Signature = nil
	data, err := (proto.MarshalOptions{Deterministic: true}).Marshal(copyMsg)
	if err != nil {
		return nil
	}
	mac := hmac.New(sha256.New, []byte(id.Secret))
	mac.Write([]byte(proto.MessageName(msg)))
	mac.Write(data)
	return mac.Sum(nil)
}

// Sign 将回执绑定至对应请求，初始请求传入空关联值。
func (id GMIdentity) Sign(msg signedGM, request []byte) {
	a := msg.GetAuth()
	a.Project = id.Project
	a.Timestamp = time.Now().UnixNano()
	a.Request = request
	a.Signature = id.digest(msg)
}

// Verify 校验项目、有效期、回执关联和签名。
func (id GMIdentity) Verify(msg signedGM, request []byte) bool {
	a := msg.GetAuth()
	if len(id.Secret) < 32 || id.Project == "" || a.GetProject() != id.Project || len(a.GetSignature()) != sha256.Size || !hmac.Equal(a.GetRequest(), request) {
		return false
	}
	age := time.Since(time.Unix(0, a.GetTimestamp()))
	return age >= -15*time.Second && age <= 15*time.Second && hmac.Equal(a.GetSignature(), id.digest(msg))
}
