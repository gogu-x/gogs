package platformrpc

import (
	"context"
	"github.com/gogu-x/gogs/conf"
	"net/http"
	"time"
)

// NewGMTClient 复用平台握手及令牌刷新，不额外启动业务 Actor。
func NewGMTClient(project string) *PfRpc {
	a := NewActorWithConfig(conf.PlatformHTTPURL, project, conf.PlatformAppKey, conf.PlatformAppSecret)
	a.scope = "gmt"
	a.client = &http.Client{Timeout: 5 * time.Second}
	return a
}

// LookupAccounts 按 UID 或账号精确查询。
func (a *PfRpc) LookupAccounts(ctx context.Context, query, out any) error {
	return a.doJSON(ctx, http.MethodPost, "/api/v1/gmt/lookup", query, out)
}

// SyncZone 推送区服准入副本。
func (a *PfRpc) SyncZone(ctx context.Context, zone any) error {
	return a.doJSON(ctx, http.MethodPut, "/api/v1/gmt/servers", zone, nil)
}
