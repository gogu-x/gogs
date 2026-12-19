package internal

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"
)

// centerRequest 仅向配置的项目中心传递本系统票据，禁止重定向转发凭证。
func centerRequest(ctx context.Context, base, path, auth, project string) (centerReply, error) {
	var reply centerReply
	denied := errors.New("center authorization failed")
	if !strings.HasPrefix(auth, "Bearer ") || len(auth) <= 7 {
		return reply, denied
	}
	payload, _ := json.Marshal(map[string]string{"app": "gmt", "project": project})
	method := "POST"
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(base, "/")+"/api/v1/sso/"+path, bytes.NewReader(payload))
	if err != nil {
		return reply, err
	}
	req.Header.Set("Authorization", auth)
	req.Header.Set("Content-Type", "application/json")
	client := http.Client{Timeout: 3 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return reply, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 || json.NewDecoder(res.Body).Decode(&reply) != nil || reply.User.Username == "" || path == "exchange" && reply.Token == "" {
		return centerReply{}, denied
	}
	return reply, nil
}

type identityKey struct{}
type centerUser struct {
	Username    string   `json:"username"`
	Approver    bool     `json:"approver"`
	Permissions []string `json:"permissions"` // 中心未下发细分授权时沿用原角色权限。
}
type centerReply struct {
	Token string     `json:"token"`
	User  centerUser `json:"user"`
}
