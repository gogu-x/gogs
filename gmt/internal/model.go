package internal

import (
	"time"

	"github.com/gogu-x/gogs/gmt/gm"
	"github.com/gogu-x/gogs/pb/sspb"
)

type node struct {
	presence *sspb.GMPresenceReq
	seen     time.Time
}
type zone struct {
	Pending  bool   `json:"pending" bson:"pending"` // 等待同步至平台。
	ID       int    `json:"id" bson:"_id"`
	Name     string `json:"name"`
	Endpoint string `json:"endpoint"`
	Test     bool   `json:"test"`
	Open     bool   `json:"open"`
	Rule     *int   `json:"rule"`
	Version  int64  `json:"version"`
	Nodes    int    `json:"nodes" bson:"-"`
	Online   int    `json:"online" bson:"-"`
}
type role struct {
	Available bool   `json:"available"` // 是否取得游戏服角色详情。
	UID       uint64 `json:"uid"`
	SID       int    `json:"sid" bson:"server_id"`
	Account   string `json:"account"`
	Name      string `json:"name"`
	Level     uint32 `json:"level"`
	Last      string `json:"last" bson:"last_login"`
	Online    bool   `json:"online"`
}
type entry struct {
	Permission string `json:"-" bson:"permission,omitempty"` // 即时查询没有关联任务，需保留可见权限。
	Time       string `json:"time"`
	Type       string `json:"type"`
	Target     string `json:"target"`
	Detail     string `json:"detail"`
	Reason     string `json:"reason"`
	Operator   string `json:"operator"`
}

const (
	sending   = "sending"   // 已登记下发，不可再次调度。
	uncertain = "uncertain" // 未收到有效执行结果，需人工核实。
	pending   = "pending"   // 等待正式服审批。
	queued    = "queued"    // 等待目标节点执行。
	rejected  = "rejected"  // 已驳回。
	completed = "completed" // 全部目标成功。
	partial   = "partial"   // 部分执行成功。
	expired   = "expired"   // 执行前已过期。
	failed    = "failed"    // 存在拒绝执行的目标。
)

type target struct {
	ExecutionID string `json:"executionId,omitempty" bson:"_id,omitempty"`
	Node        *int   `json:"node,omitempty" bson:"node,omitempty"` // 节点 0 有效，空值表示还未绑定节点。

	UID      uint64 `json:"uid"`
	SID      int    `json:"sid"`
	Expected *int64 `json:"expected,omitempty" bson:"before,omitempty"` // 历史任务中审核过的余额。
	Output   string `json:"output,omitempty"`                           // 目标节点的回执内容。
	Result   string `json:"result"`
}

// execution 将每个目标的执行结果独立保存，允许只更新一条回执。
type execution struct {
	TaskID   string `bson:"task_id"`
	Position int    `bson:"position"`
	Target   target `bson:",inline"`
}

type task struct {
	ReadOnly       bool           `json:"readOnly,omitempty" bson:"read_only,omitempty"`
	Scope          gm.Scope       `json:"scope" bson:"scope,omitempty"`
	Mode           gm.ExecuteMode `json:"mode" bson:"mode,omitempty"`
	Environment    string         `json:"environment" bson:"environment,omitempty"`
	CatalogVersion string         `json:"-" bson:"catalog_version,omitempty"`
	RowCount       int            `json:"-" bson:"row_count,omitempty"`
	ExpiresAt      int64          `json:"expiresAt,omitempty" bson:"expires_at,omitempty"`
	Approver       string         `json:"approver,omitempty" bson:"approver,omitempty"`
	Preview        string         `json:"preview,omitempty" bson:"-"`
	Total          *uint64        `json:"total,omitempty" bson:"-"`
	Submitter      string         `json:"submitter"`
	ID             string         `json:"id" bson:"_id"`
	Time           string         `json:"time"`
	Rows           []target       `json:"rows" bson:"rows,omitempty"`
	Command        string         `json:"command"`                 // 发往游戏服的指令行。
	LegacyItem     int32          `json:"-" bson:"item,omitempty"` // 兼容原任务存档。
	LegacyDelta    int64          `json:"-" bson:"delta,omitempty"`
	Reason         string         `json:"reason"`
	Status         string         `json:"status"`
	Approved       bool           `json:"approved"`
}

// stamp 返回可排序的时间。
func stamp() string { return time.Now().UTC().Format(time.RFC3339Nano) }
