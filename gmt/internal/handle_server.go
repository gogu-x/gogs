package internal

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/gogu-x/tree"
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
	s.audit(entry{Time: stamp(), Type: op, Target: strconv.Itoa(id), Detail: z.Name, Reason: in.Reason, Operator: r.username})
	return response{data: z}
}

type syncZones struct{}
type zoneResult struct {
	sent zone // 准入副本的推送结果。
	err  error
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
