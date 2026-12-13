package platformrpc

import (
	"context"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"time"

	"github.com/gogu-x/gogs/conf"
	"github.com/gogu-x/gogs/def"
	"github.com/gogu-x/tree"
	"github.com/gogu-x/tree/tlog"
)

type routeHandler func(ctx context.Context, msg any) (any, error)

// PfRpc bridges gate/game actor requests to the standalone platform service over pure HTTP/JSON.
type PfRpc struct {
	scope     string // GMT 使用独立的服务端接口权限。
	baseURL   string
	projectID string
	appKey    string
	appSecret string
	client    *http.Client
	routes    map[reflect.Type]routeHandler

	mu           sync.RWMutex
	projectToken string
	tokenExpiry  time.Time
}

func NewActor() *PfRpc {
	return &PfRpc{routes: make(map[reflect.Type]routeHandler)}
}

func NewActorWithConfig(baseURL, projectID, appKey, appSecret string) *PfRpc {
	return &PfRpc{
		baseURL:   strings.TrimRight(baseURL, "/"),
		projectID: projectID,
		appKey:    appKey,
		appSecret: appSecret,
		routes:    make(map[reflect.Type]routeHandler),
	}
}

func (a *PfRpc) Name() string     { return def.PF }
func (a *PfRpc) MailboxSize() int { return 1000000 }

func (a *PfRpc) register(msg any, fn routeHandler) {
	if a.routes == nil {
		a.routes = make(map[reflect.Type]routeHandler)
	}
	a.routes[reflect.TypeOf(msg)] = fn
}

func (a *PfRpc) OnInit(_ tree.Context) {
	if a.baseURL == "" {
		a.baseURL = strings.TrimRight(conf.PlatformHTTPURL, "/")
	}
	if a.projectID == "" {
		a.projectID = conf.PlatformProjectID
	}
	if a.appKey == "" {
		a.appKey = conf.PlatformAppKey
	}
	if a.appSecret == "" {
		a.appSecret = conf.PlatformAppSecret
	}
	a.client = &http.Client{
		Timeout: 5 * time.Second,
		Transport: &http.Transport{
			MaxIdleConns:        256,
			MaxIdleConnsPerHost: 256,
			IdleConnTimeout:     90 * time.Second,
		},
	}
	a.registerRoutes()
	tlog.Log.Info("rpc/platform: pure HTTP client ready base=%s project=%s", a.baseURL, a.projectID)
}

func (a *PfRpc) HandleMessage(ctx tree.Context, msg any) {
	f := ctx.RequestEnvelope()
	if f == nil {
		return
	}
	go func() {
		resp, err := a.Call(context.Background(), msg)
		f.Respond(resp, err)
	}()
}

func (a *PfRpc) Call(ctx context.Context, msg any) (any, error) {
	fn, ok := a.routes[reflect.TypeOf(msg)]
	if !ok {
		return nil, fmt.Errorf("rpc/platform: no HTTP route for %T", msg)
	}
	return fn(ctx, msg)
}

func (a *PfRpc) OnStop(_ tree.Context) {
	if a.client != nil {
		a.client.CloseIdleConnections()
	}
}
