package platformrpc

import (
	"context"
	"net/http"
	"net/url"
)

func (a *PfRpc) registerOrderRoutes() {
	a.register(&CreateOrderReq{}, a.onCreateOrder)
	a.register(&QueryOrderReq{}, a.onQueryOrder)
}

func (a *PfRpc) onCreateOrder(ctx context.Context, msg any) (any, error) {
	req := msg.(*CreateOrderReq)
	var out OrderAck
	if err := a.doJSON(ctx, http.MethodPost, "/api/v1/orders", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (a *PfRpc) onQueryOrder(ctx context.Context, msg any) (any, error) {
	req := msg.(*QueryOrderReq)
	var out OrderDetail
	path := "/api/v1/orders/" + url.PathEscape(req.OrderID)
	if err := a.doJSON(ctx, http.MethodGet, path, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
