package platformrpc

// ErrCode defines platform HTTP/JSON error codes (pure Go, no protobuf).
type ErrCode int32

const (
	ErrCodeOK              ErrCode = 0
	ErrCodeUnknown         ErrCode = -1
	ErrCodeParam           ErrCode = -2
	ErrCodeUnauthorized    ErrCode = -1001
	ErrCodeLoginInProgress ErrCode = -1002
	ErrCodeServerNotFound  ErrCode = -1003
	ErrCodeUsernameExists  ErrCode = -2001
	ErrCodeWrongPassword   ErrCode = -2002
	ErrCodeInternal        ErrCode = -2003
	ErrCodeAccountNotFound ErrCode = -2004
	ErrCodeInvalidToken    ErrCode = -2005
	ErrCodeGuildExists     ErrCode = -3001
	ErrCodeGuildNotFound   ErrCode = -3002
	ErrCodeAlreadyInGuild  ErrCode = -3003
	ErrCodeNotInGuild      ErrCode = -3004
	ErrCodeOrderNotFound   ErrCode = -7001
)

type OrderStatus int32

const (
	OrderStatusPending   OrderStatus = 0
	OrderStatusPaid      OrderStatus = 1
	OrderStatusDelivered OrderStatus = 2
)

type HandshakeReq struct {
	ProjectID string `json:"project_id"`
	AppKey    string `json:"app_key"`
	AppSecret string `json:"app_secret"`
	Scope     string `json:"scope"`
}

type HandshakeAck struct {
	Token     string `json:"token"`
	ExpiresIn int    `json:"expires_in"`
}

type ClientInfo struct {
	Channel string `json:"channel"`
}

type RegisterReq struct {
	Code       string      `json:"code,omitempty"`
	ClientInfo *ClientInfo `json:"client_info,omitempty" bson:"client_info,omitempty"`
	Channel    string      `json:"channel,omitempty"`
	Account    string      `json:"account"`
	Password   string      `json:"password"`
	ServerID   uint32      `json:"server_id"`
}

type LoginReq struct {
	ClientInfo *ClientInfo `json:"client_info,omitempty" bson:"client_info,omitempty"`
	Channel    string      `json:"channel,omitempty"`
	Account    string      `json:"account"`
	Password   string      `json:"password"`
	Code       string      `json:"code,omitempty"`
	ServerID   uint32      `json:"server_id"`
}

type AuthAck struct {
	Code     ErrCode `json:"code"`
	UID      uint64  `json:"uid"`
	Token    string  `json:"token"`
	ServerID uint32  `json:"server_id"`
	Channel  string  `json:"channel,omitempty"`
	OpenID   string  `json:"open_id,omitempty"`
	Reason   string  `json:"reason,omitempty"`
}

type VerifyTokenReq struct {
	Token string `json:"token"`
}

type VerifyAck struct {
	Valid bool    `json:"valid"`
	UID   uint64  `json:"uid"`
	Code  ErrCode `json:"code"`
}

type GetServerListReq struct {
	Code    string `json:"code,omitempty"`
	Channel string `json:"channel,omitempty"`
	Account string `json:"account"`
}

type ServerAccount struct {
	ServerID uint32 `json:"server_id"`
	UID      uint64 `json:"uid"`
}

type ServerListAck struct {
	Code     ErrCode         `json:"code"`
	Accounts []ServerAccount `json:"accounts"`
}

type CreateOrderReq struct {
	UID       uint64            `json:"uid"`
	ServerID  string            `json:"server_id"`
	ProductID string            `json:"product_id"`
	Amount    int64             `json:"amount,omitempty"`
	Channel   string            `json:"channel,omitempty"`
	Extra     map[string]string `json:"extra,omitempty"`
}

type OrderAck struct {
	Code           ErrCode           `json:"code"`
	OrderID        string            `json:"order_id"`
	Channel        string            `json:"channel,omitempty"`
	ChannelOrderID string            `json:"channel_order_id,omitempty"`
	PayParams      map[string]string `json:"pay_params,omitempty"`
}

type QueryOrderReq struct {
	OrderID string `json:"order_id"`
}

type OrderDetail struct {
	Code           ErrCode           `json:"code"`
	OrderID        string            `json:"order_id"`
	Channel        string            `json:"channel,omitempty"`
	ChannelOrderID string            `json:"channel_order_id,omitempty"`
	UID            uint64            `json:"uid"`
	ProductID      string            `json:"product_id"`
	Amount         int64             `json:"amount,omitempty"`
	ServerID       string            `json:"server_id"`
	Status         OrderStatus       `json:"status"`
	PayParams      map[string]string `json:"pay_params,omitempty"`
}
