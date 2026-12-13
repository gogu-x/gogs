package internal

import (
	"github.com/gogu-x/gogs/pb/sspb"
	"github.com/gogu-x/tree"
)

type dispatch struct{}

// register 统一注册业务消息和平台同步结果。
func (s *GMTActor) register() {
	tree.RegisterFunc(&s.handlers, &sspb.GMPresenceReq{}, s.onPresence)
	tree.RegisterFunc(&s.handlers, &webRequest{}, s.onWeb)
	tree.RegisterFunc(&s.handlers, &syncZones{}, s.onSyncZones)
	tree.RegisterFunc(&s.handlers, &zoneResult{}, s.onZoneResult)
	tree.RegisterFunc(&s.handlers, &lookupResult{}, s.onLookup)
	tree.RegisterFunc(&s.handlers, &dispatch{}, s.dispatch)
}
