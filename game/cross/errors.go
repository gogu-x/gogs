package cross

import "errors"

var (
	// ErrUnavailable 表示当前无可用跨服节点或本地跨服客户端未处于就绪态。
	ErrUnavailable = errors.New("cross client: cross service unavailable")
	// ErrInvalidRequest 表示跨服调用参数或房间路由编号无效。
	ErrInvalidRequest = errors.New("cross client: invalid cross request")
)
