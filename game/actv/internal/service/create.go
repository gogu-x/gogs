package service

import (
	actvconf "github.com/gogu-x/gogs/game/actv/internal/conf"
	"github.com/gogu-x/gogs/game/actv/internal/trigger"
	"github.com/gogu-x/gogs/glconf"
	"github.com/gogu-x/tree/tlog"
)

// NewActvConfig 由配置行和实例元数据组装模板使用的运行时配置。
func NewActvConfig(row *glconf.ActvOnlineCfg, meta *ActvMeta) actvconf.ActvConfig {
	return actvconf.ActvConfig{
		ID:        uint64(row.GetID()),
		Type:      int32(meta.GetTemplateType()),
		ConfigRow: row,
		Target:    row.GetSignDays(),
		Scope:     int32(meta.GetOwnerScope()),
		StartTime: meta.GetStartTs(),
		EndTime:   meta.GetEndTs(),
	}
}

// FilterServerPlans 保留模板已注册且声明为服务器归属的时间规则；其余按原因汇总记录日志。
// 联盟、玩家归属的活动需要按联盟/玩家创建，当前版本暂不由定时器创建。
func (as *ActvService) FilterServerPlans(plans []*trigger.Plan) []*trigger.Plan {
	result := make([]*trigger.Plan, 0, len(plans))
	unregistered := make(map[TemplateType]int)
	otherScope := make(map[OwnerScope]int)
	for _, plan := range plans {
		scope, ok := as.TplScope(TemplateType(plan.TemplateType))
		switch {
		case !ok:
			unregistered[TemplateType(plan.TemplateType)]++
		case scope != ScopeServer:
			otherScope[scope]++
		default:
			result = append(result, plan)
		}
	}
	for templateType, count := range unregistered {
		tlog.Log.Info("[actv/ActvService.FilterServerPlans] 活动模板未注册，跳过, template=%v count=%v", templateType, count)
	}
	for scope, count := range otherScope {
		tlog.Log.Info("[actv/ActvService.FilterServerPlans] 非服务器归属活动暂不由定时器创建，跳过, scope=%v count=%v", scope, count)
	}
	return result
}

// CreateDueServerActs 按时间规则创建 now 时刻处于有效期内、尚未存在的服务器活动实例。
// 实例编号由配置和轮次确定，已存在（含启动时从库中恢复）的实例不会重复创建。返回新创建的实例。
func (as *ActvService) CreateDueServerActs(plans []*trigger.Plan, now int64) []*Actv {
	var created []*Actv
	for _, plan := range plans {
		for _, round := range plan.SettlementRounds(now) {
			actvID := plan.InstanceID(round.Round)
			if as.GetActvByID(actvID) != nil {
				continue
			}
			if actv := as.createServerRound(plan, round); actv != nil {
				created = append(created, actv)
			}
		}
	}
	return created
}

// createServerRound 为定时器和管理指令创建一个尚不存在的区服活动实例。
func (as *ActvService) createServerRound(plan *trigger.Plan, round trigger.Round) *Actv {
	actvID := plan.InstanceID(round.Round)
	meta := &ActvMeta{
		ActvID:       actvID,
		StartTs:      round.StartTs,
		EndTs:        round.EndTs,
		CfgID:        plan.CfgID,
		OwnerID:      as.serverID,
		OwnerScope:   ScopeServer,
		TemplateType: TemplateType(plan.TemplateType),
	}
	actv := as.NewActv(meta, NewActvConfig(plan.Cfg, meta))
	if actv == nil || !as.AddActv(actv) {
		tlog.Log.Error("[actv/ActvService.CreateDueServerActvs] 活动实例创建失败, actv=%v config=%v round=%v",
			actvID, plan.CfgID, round.Round)
		return nil
	}
	as.Loaded(actv) // 新实例没有存盘数据，组件为初始值。
	tlog.Log.Info("[actv/ActvService.CreateDueServerActvs] 创建活动实例, actv=%v config=%v round=%v start=%v end=%v",
		actvID, plan.CfgID, round.Round, round.StartTs, round.EndTs)
	return actv
}

// OpenCurrentServerActv 只补开唯一进行中的区服轮次，跳过预告和历史结算轮次。
// 已存在的实例必须与当前配置匹配，不能重开已结束的实例或覆盖旧数据。
func (as *ActvService) OpenCurrentServerActv(plan *trigger.Plan, now int64) (*ActvMeta, string) {
	if plan == nil || plan.Cfg == nil || plan.CfgID <= 0 {
		return nil, "invalid_activity"
	}
	scope, ok := as.TplScope(TemplateType(plan.TemplateType))
	if !ok || scope != ScopeServer {
		return nil, "invalid_activity"
	}
	var current trigger.Round
	for _, round := range plan.ActiveRounds(now) {
		if round.StartTs <= now && now < round.EndTs {
			if current.Round != 0 {
				return nil, "conflict"
			}
			current = round
		}
	}
	if current.Round == 0 {
		return nil, "not_due"
	}
	actv := as.GetActvByID(plan.InstanceID(current.Round))
	if actv == nil {
		actv = as.createServerRound(plan, current)
		if actv == nil {
			return nil, "invalid_activity"
		}
	}
	meta := actv.GetMeta()
	if !actv.IsDataReady() || actv.IsEnded() || meta.GetOwnerScope() != ScopeServer ||
		meta.GetOwnerID() != as.serverID || meta.GetCfgID() != plan.CfgID ||
		meta.GetTemplateType() != TemplateType(plan.TemplateType) ||
		meta.GetStartTs() != current.StartTs || meta.GetEndTs() != current.EndTs {
		return nil, "conflict"
	}
	as.startDueActv(actv, now)
	if !meta.Started {
		return nil, "not_due"
	}
	return meta, ""
}

// EndDueActvs 结束已到结束时间的进行中活动。
func (as *ActvService) EndDueActvs(now int64) {
	for _, actv := range as.orderedActvs {
		meta := actv.GetMeta()
		if !actv.IsDataReady() || actv.IsEnded() || meta.GetEndTs() <= 0 || now < meta.GetEndTs() {
			continue
		}
		if meta.IsExpired(now) {
			actv.closeTasks()
			meta.State = StateEnded
			meta.MarkDirty()
			tlog.Log.Info("[actv/ActvService.EndDueActvs] 活动已过结算期，关闭并等待存盘清理, actv=%v", meta.GetActvID())
			continue
		}
		as.EndActv(meta.GetActvID())
	}
}
