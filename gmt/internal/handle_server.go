package internal

import (
	"context"
	"encoding/json"
	"github.com/gogu-x/tree"
	"github.com/gogu-x/tree/tlog"
	"strconv"
	"strings"
	"time"
)

// saveZone 校验项目内区服变更，只有新增请求允许新编号。
func (s *GMTActor) saveZone(r *webRequest) response {
	var in struct {
		zone
		Reason string `json:"reason"`
	}
	if json.Unmarshal(r.body, &in) != nil {
		return response{code: "invalid", status: 400}
	}
	z := in.zone
	z.Name, z.Endpoint = strings.TrimSpace(z.Name), strings.TrimSpace(z.Endpoint)
	z.Nodes, z.Online = 0, 0
	id := z.ID
	create := r.create
	if id < 1 || id > 999999 || z.Name == "" || z.Endpoint == "" || strings.TrimSpace(in.Reason) == "" || (!create && r.id != strconv.Itoa(id)) || z.Rule != nil && (*z.Rule < 0 || *z.Rule > 2) {
		return response{code: "invalid", status: 400}
	}

	old, exists := s.zones[id]
	if create == exists || old.Version != z.Version {
		return response{code: "conflict", status: 409}
	}
	z.Version++
	z.Pending = true
	if err := s.store.persistZone(s.run, z, create); err != nil {
		return response{code: "save_failed", status: 409}
	}

	s.zones[id] = z
	s.publish(z)
	op := "zone_update"
	if create {
		op = "zone_create"
	} else if old.Open != z.Open {
		op = "maintenance"
		if z.Open {
			op = "open"
		}
	}
	s.audit(entry{stamp(), op, strconv.Itoa(id), z.Name, in.Reason, r.username})
	return response{data: z}
}

type syncZones struct{}
type zoneResult struct {
	sent zone // 准入副本的推送结果。
	err  error
}

// onSyncZones 定期重试尚未确认的准入变更。
func (s *GMTActor) onSyncZones(_ tree.Context, _ *syncZones) {
	for _, z := range s.zones {
		if z.Pending {
			s.publish(z)
		}
	}
}

// publish 同一区服的更新串行发送，避免旧版本覆盖新配置。
func (s *GMTActor) publish(z zone) {
	if s.syncing[z.ID] {
		return
	}
	s.syncing[z.ID] = true
	go func() {
		ctx, cancel := context.WithTimeout(s.run, 6*time.Second)
		defer cancel()
		err := s.platform.SyncZone(ctx, z)
		tree.Send(s.self, &zoneResult{sent: z, err: err})
	}()
}

// onZoneResult 只确认当前版本，失败时等待下次重试。
func (s *GMTActor) onZoneResult(_ tree.Context, result *zoneResult) {
	id := result.sent.ID
	delete(s.syncing, id)
	current := s.zones[id]
	if current.Version != result.sent.Version {
		s.publish(current)
		return
	}
	if result.err != nil {
		tlog.Error("[gmt/zone] 准入同步失败, sid=%v", id)
		return
	}
	if err := s.store.confirmZone(s.run, current); err != nil {
		tlog.Error("[gmt/zone] 保存同步状态失败, sid=%v err=%v", id, err)
		return
	}
	current.Pending = false
	s.zones[id] = current

}
