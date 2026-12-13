package conn

import (
	"github.com/gogu-x/gogs/def"
	"github.com/gogu-x/gogs/gate/constant"
	"github.com/gogu-x/gogs/pb/cspb/pb_auth"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
	"github.com/gogu-x/gogs/pb/cspb/pb_gateway"
	"github.com/gogu-x/gogs/rpc/platformrpc"
	"github.com/gogu-x/tree"
	"github.com/gogu-x/tree/tlog"
)

// Forward the channel separately from the one-time credential.
func clientInfo(info *pb_gateway.ClientInfo) *platformrpc.ClientInfo {
	if info == nil {
		return nil
	}
	return &platformrpc.ClientInfo{Channel: info.Channel}
}

// onLogin 请求平台验证登录
func (c *Conn) onLogin(ctx tree.Context, msg interface{}) {
	req := msg.(*pb_gateway.LoginReq)
	platformPID, available := ctx.Lookup(def.PF)
	if !available {
		c.state = StateAnon
		c.WriteWsMsg(&pb_gateway.LoginAck{Code: pb_common.ErrCode_INTERNAL})
		return
	}
	plReq := &platformrpc.LoginReq{
		Channel: req.GetClientInfo().GetChannel(), Code: req.AuthCode,
		ClientInfo: clientInfo(req.ClientInfo),
		Account:    req.Account,
		Password:   req.Password,
		ServerID:   req.ServerId,
	}
	ctx.RequestCallback(platformPID, plReq, c.authLoginCb)
}

// authLoginCb preserves the platform result before opening a game session.
func (c *Conn) authLoginCb(ctx tree.Context, ret interface{}, err error) {
	ack, valid := ret.(*platformrpc.AuthAck)
	if err != nil || !valid || ack == nil {
		c.state = StateAnon
		tlog.Log.Warn("ConnActor[%d]: uid=%d LoginReq err=%v response=%T", c.connID, c.uid, err, ret)
		c.WriteWsMsg(&pb_gateway.LoginAck{Code: pb_common.ErrCode_INTERNAL})
		return
	}
	if ack.Code != platformrpc.ErrCodeOK {
		c.state = StateAnon
		c.WriteWsMsg(&pb_gateway.LoginAck{Code: platformCode(ack.Code)})
		return
	}
	c.uid = ack.UID
	c.token = ack.Token
	c.serverID = ack.ServerID
	c.nodeID = ""
	c.state = StateLoggIng
	//进入game gate 验证
	req := &pb_auth.LoginGameReq{
		UID:      ack.UID,
		ServerID: ack.ServerID,
	}
	// 起来game gate流
	err = c.OpenSteam(ctx, req)
	if err != nil {
		c.state = StateAnon
		tlog.Log.Info("ConnActor[%d]: open game stream: %v", c.connID, err)
		c.WriteWsMsg(&pb_gateway.LoginAck{Code: pb_common.ErrCode_INTERNAL})
		return
	}
}

// LoginAck 游戏登录回调信息
func (c *Conn) LoginAck(_ tree.Context, msg interface{}) {
	req := msg.(*pb_auth.LoginGameAck)
	if req.GetCode() != pb_common.ErrCode_OK {
		c.state = StateAnon
		tlog.Log.Warn("LoginAck code err: %d", req.GetCode())
		c.WriteWsMsg(&pb_gateway.LoginAck{Code: req.GetCode()})
		return
	}
	c.state = StateAuthed
	c.uid = req.GetUid()
	tlog.Log.Info("LoginAck succeeded: uid=%d", c.uid)
	c.WriteWsMsg(&pb_gateway.LoginAck{Code: pb_common.ErrCode_OK, ServerTime: req.GetServerTime()})
}

func (c *Conn) onRegister(ctx tree.Context, msg interface{}) {
	req := msg.(*pb_gateway.RegisterReq)
	if req.ServerId == 0 {
		c.state = StateAnon
		c.WriteWsMsg(&pb_gateway.RegisterAck{Code: pb_common.ErrCode_PARAM})
		return
	}
	c.state = StateRegIng
	gatePID, ok := tree.Lookup(constant.ActorGateServer)
	if !ok {
		c.state = StateAnon
		c.WriteWsMsg(&pb_gateway.RegisterAck{Code: pb_common.ErrCode_SERVER_NOT_FOUND})
		return
	}
	tree.RequestCallback(gatePID, &constant.GetServerGrpcClientReq{ServerId: req.ServerId}, ctx.Self(), func(cbCtx tree.Context, ret interface{}, err error) {
		ack, valid := ret.(*constant.GetServerGrpcClientAck)
		if err != nil || !valid || ack == nil || ack.Grpc == nil {
			c.state = StateAnon
			tlog.Log.Warn("ConnActor[%d]: register rejected, server=%d unavailable: %v", c.connID, req.ServerId, err)
			c.WriteWsMsg(&pb_gateway.RegisterAck{Code: pb_common.ErrCode_SERVER_NOT_FOUND})
			return
		}
		platformPID, available := cbCtx.Lookup(def.PF)
		if !available {
			c.state = StateAnon
			c.WriteWsMsg(&pb_gateway.RegisterAck{Code: pb_common.ErrCode_INTERNAL})
			return
		}
		plReq := &platformrpc.RegisterReq{
			Channel: req.GetClientInfo().GetChannel(), Code: req.AuthCode,
			ClientInfo: clientInfo(req.ClientInfo),
			Account:    req.Account,
			Password:   req.Password,
			ServerID:   req.ServerId,
		}
		cbCtx.RequestCallback(platformPID, plReq, c.regCb)
	})
}

func (c *Conn) regCb(ctx tree.Context, ret interface{}, err error) {
	c.state = StateAnon
	ack, valid := ret.(*platformrpc.AuthAck)
	if err != nil || !valid || ack == nil {
		tlog.Log.Warn("ConnActor[%d]: regCb: %v", c.connID, err)
		c.WriteWsMsg(&pb_gateway.RegisterAck{Code: pb_common.ErrCode_INTERNAL})
		return
	}
	if ack.Code != platformrpc.ErrCodeOK {
		c.WriteWsMsg(&pb_gateway.RegisterAck{Code: platformCode(ack.Code)})
		return
	}
	c.uid = ack.UID
	c.token = ack.Token
	c.serverID = ack.ServerID
	c.nodeID = ""
	tlog.Log.Info("ConnActor[%d]: uid=%d registered -> server=%d node=%s", c.connID, c.uid, c.serverID, c.nodeID)
	c.WriteWsMsg(&pb_gateway.RegisterAck{Code: pb_common.ErrCode_OK})
}

func (c *Conn) onGetServerList(ctx tree.Context, msg interface{}) {
	req := msg.(*pb_gateway.GetServerListReq)
	platformPID, available := ctx.Lookup(def.PF)
	if !available {
		c.WriteWsMsg(&pb_gateway.ServerListAck{Code: pb_common.ErrCode_INTERNAL})
		return
	}
	ctx.RequestCallback(platformPID, &platformrpc.GetServerListReq{Account: req.Account, Channel: req.GetClientInfo().GetChannel(), Code: req.AuthCode}, c.getServerListCb)
}

func (c *Conn) getServerListCb(_ tree.Context, ret interface{}, err error) {
	resp, valid := ret.(*platformrpc.ServerListAck)
	if err != nil || !valid || resp == nil {
		tlog.Log.Warn("ConnActor[%d]: getServerListCb: %v", c.connID, err)
		c.WriteWsMsg(&pb_gateway.ServerListAck{Code: pb_common.ErrCode_INTERNAL})
		return
	}
	if resp.Code != platformrpc.ErrCodeOK {
		c.WriteWsMsg(&pb_gateway.ServerListAck{Code: platformCode(resp.Code)})
		return
	}
	accounts := make([]*pb_gateway.ServerAccount, 0, len(resp.Accounts))
	for _, account := range resp.Accounts {
		accounts = append(accounts, &pb_gateway.ServerAccount{ServerId: account.ServerID, Uid: account.UID})
	}
	tlog.Log.Info("ConnActor[%d]: getServerListCb: accounts=%v", c.connID, accounts)
	c.WriteWsMsg(&pb_gateway.ServerListAck{Code: pb_common.ErrCode_OK, Accounts: accounts})
}

// platformCode 将平台错误码转换为客户端错误码。
func platformCode(code platformrpc.ErrCode) pb_common.ErrCode {
	switch code {
	case platformrpc.ErrCodeOK, platformrpc.ErrCodeUnknown, platformrpc.ErrCodeParam, platformrpc.ErrCodeUnauthorized, platformrpc.ErrCodeLoginInProgress, platformrpc.ErrCodeServerNotFound, platformrpc.ErrCodeUsernameExists, platformrpc.ErrCodeWrongPassword, platformrpc.ErrCodeInternal, platformrpc.ErrCodeAccountNotFound, platformrpc.ErrCodeGuildExists, platformrpc.ErrCodeGuildNotFound, platformrpc.ErrCodeAlreadyInGuild, platformrpc.ErrCodeNotInGuild:
		return pb_common.ErrCode(code)
	default:
		return pb_common.ErrCode_INTERNAL
	}
}
