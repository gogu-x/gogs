package kit

import "github.com/gogu-x/gogs/pb/sspb"

// Source 标识玩家归属的 Game 节点（ServerID 与 NodeID）。
type Source struct {
	ServerID int
	NodeID   int
}

// Valid 检查归属 Game 节点标识是否合法。
func (s Source) Valid() bool {
	return s.ServerID > 0 && s.NodeID > 0
}

// Endpoint 表示跨服房间中一名玩家在归属服的完整回投定位。
type Endpoint struct {
	UID    uint64
	Source Source
}

// EndpointFromProto 从内部协议结构解析玩家跨服定位并校验必填项。
func EndpointFromProto(ep *sspb.CrossPlayerEndpoint) (Endpoint, bool) {
	if ep == nil || ep.GetUid() == 0 || ep.GetServerId() == 0 || ep.GetNodeId() == 0 {
		return Endpoint{}, false
	}
	return Endpoint{
		UID: ep.GetUid(),
		Source: Source{
			ServerID: int(ep.GetServerId()),
			NodeID:   int(ep.GetNodeId()),
		},
	}, true
}

// ToProto 将玩家跨服定位转换为内部协议结构。
func (e Endpoint) ToProto() *sspb.CrossPlayerEndpoint {
	return &sspb.CrossPlayerEndpoint{
		Uid:      e.UID,
		ServerId: uint32(e.Source.ServerID),
		NodeId:   uint32(e.Source.NodeID),
	}
}
