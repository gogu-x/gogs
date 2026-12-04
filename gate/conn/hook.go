package conn

import (
	"encoding/binary"
	"reflect"

	"github.com/gogu-x/tree/codec"
	"google.golang.org/protobuf/proto"
)

// RegHookHandle 注册来自客户端的请求处理方法。
func (c *Conn) RegHookHandle(msg proto.Message, handler hookHandler) {
	c.hook[reflect.TypeOf(msg)] = handler
}

// registerGameHook 仅在来自 Game 的下行协议帧上调用指定方法。
func (c *Conn) registerGameHook(msg proto.Message, handler hookHandler) {
	if id, ok := protoMsgID(reflect.TypeOf(msg)); ok {
		c.gameHooks[id] = handler
	}
}

// protoMsgID 返回消息类型在 ProtoCodec 中的 2 字节编号；类型未注册时返回 false。
func protoMsgID(msgType reflect.Type) (uint16, bool) {
	sample, ok := reflect.New(msgType.Elem()).Interface().(proto.Message)
	if !ok {
		return 0, false
	}
	data, err := codec.ProtoCodec.Marshal(sample)
	if err != nil || len(data) < 2 {
		return 0, false
	}
	return binary.BigEndian.Uint16(data[:2]), true
}

// frameMsgID 读取 ProtoCodec 编码数据开头的 2 字节消息编号。
func frameMsgID(payload []byte) (uint16, bool) {
	if len(payload) < 2 {
		return 0, false
	}
	return binary.BigEndian.Uint16(payload[:2]), true
}
