package platformrpc

import (
	"context"
	"net/http"
	"net/url"
)

func (a *PfRpc) registerAuthRoutes() {
	a.register(&RegisterReq{}, a.onRegister)
	a.register(&LoginReq{}, a.onLogin)
	a.register(&VerifyTokenReq{}, a.onVerifyToken)
	a.register(&GetServerListReq{}, a.onGetServerList)
}

func (a *PfRpc) onRegister(ctx context.Context, msg any) (any, error) {
	req := msg.(*RegisterReq)
	var out AuthAck
	if err := a.doJSON(ctx, http.MethodPost, "/api/v1/auth/register", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (a *PfRpc) onLogin(ctx context.Context, msg any) (any, error) {
	req := msg.(*LoginReq)
	var out AuthAck
	if err := a.doJSON(ctx, http.MethodPost, "/api/v1/auth/login", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (a *PfRpc) onVerifyToken(ctx context.Context, msg any) (any, error) {
	req := msg.(*VerifyTokenReq)
	var out VerifyAck
	if err := a.doJSON(ctx, http.MethodPost, "/api/v1/auth/verify", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (a *PfRpc) onGetServerList(ctx context.Context, msg any) (any, error) {
	req := msg.(*GetServerListReq)
	var out ServerListAck
	if req.Code != "" {
		if err := a.doJSON(ctx, http.MethodPost, "/api/v1/auth/servers", req, &out); err != nil {
			return nil, err
		}
		return &out, nil
	}
	path := "/api/v1/auth/servers?account=" + url.QueryEscape(req.Account)
	if req.Channel != "" {
		path += "&channel=" + url.QueryEscape(req.Channel)
	}
	if err := a.doJSON(ctx, http.MethodGet, path, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
