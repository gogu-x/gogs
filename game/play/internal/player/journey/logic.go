package journey

import (
	"maps"
	"math"
	"time"

	"github.com/gogu-x/gogs/glconf"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_journey"
	"github.com/gogu-x/tree/tlog"
)

// Owner 限定修炼逻辑可访问的玩家数据。
type Owner interface {
	GetUID() uint64
	GetJourney() *State
	SetJourney(*State)
	MarkDirty()
}

// Apply 在角色 Actor 内结算修为并检查请求版本、领取条件和库存。
func Apply(owner Owner, req *pb.JourneyReq, now time.Time) *pb.JourneyAck {
	ack := &pb.JourneyAck{RequestId: req.GetRequestId(), Code: pb_common.ErrCode_CONFIG_UNAVAILABLE}
	rule := glconf.GetCultivationRuleCfgNoErr(1)
	if rule == nil || rule.GetOfflineSeconds() <= 0 || rule.GetCooldownMS() < 0 {
		return ack
	}
	stamp := now.UnixMilli()
	s := owner.GetJourney()
	if s == nil {
		initial := glconf.GetCultivationRealmCfgNoErr(rule.GetInitialRealm())
		pills := glconf.GetAllCultivationPillCfg()
		if initial == nil || len(pills) == 0 {
			return ack
		}
		s = &State{RealmID: initial.GetCfgID(), Updated: stamp, Version: 1, Pills: map[int32]int32{}, Lifetime: map[string]int32{}, Claims: map[int32]bool{}}
		for _, p := range pills {
			if p.GetInitialCount() < 0 || p.GetGain() <= 0 {
				return ack
			}
			s.GetPills()[p.GetCfgID()] = p.GetInitialCount()
		}
		owner.SetJourney(s)
		owner.MarkDirty()
	}
	realm := glconf.GetCultivationRealmCfgNoErr(s.GetRealmID())
	if realm == nil || realm.GetRequired() < 0 || realm.GetPerMinute() < 0 {
		return ack
	}
	day := now.Format("2006-01-02")
	if day > s.GetDay() {
		s.resetDay(day)
		owner.MarkDirty()
	}
	if s.advance(stamp, rule, realm) {
		owner.MarkDirty()
	}
	action := req.GetAction()
	code := pb_common.ErrCode_OK
	switch {
	case req.GetRequestId() == 0:
		code = pb_common.ErrCode_PARAM
	case action == pb.JourneyAction_JOURNEY_QUERY:
	case action == pb.JourneyAction_JOURNEY_VISIT_CULTIVATION:
		if s.GetDaily()["visit"] == 0 {
			s.increment("visit")
			s.SetVersion(s.GetVersion() + 1)
			owner.MarkDirty()
		}
	case req.GetExpectedRevision() != s.GetVersion():
		code = pb_common.ErrCode_STALE_REVISION
	case stamp < s.GetNextAction():
		code = pb_common.ErrCode_INVALID_ITEM_STATE
	default:
		before := s.GetVersion()
		code = s.operate(req, realm)
		if code == pb_common.ErrCode_OK {
			s.SetVersion(before + 1)
			s.SetNextAction(stamp + int64(rule.GetCooldownMS()))
			owner.MarkDirty()
			tlog.Info("[journey/Apply] 更新修炼状态, action=%v, target=%v, before=%v, after=%v, pid=%v", action, req.GetTarget(), before, s.GetVersion(), owner.GetUID())
		}
	}
	ack.Code = code
	ack.Revision = s.GetVersion()
	ack.RealmId = s.GetRealmID()
	ack.Progress = s.GetProgress()
	ack.Pills = maps.Clone(s.GetPills())
	for _, task := range glconf.GetAllJourneyTaskCfg() {
		if task.GetCategory() != 0 {
			ack.Tasks = append(ack.Tasks, s.taskState(task))
		}
	}
	return ack
}

// resetDay 清除前一自然日的进度与领取标记，并使旧页面版本失效。
func (s *State) resetDay(day string) {
	s.SetDay(day)
	s.SetDaily(map[string]int32{})
	s.SetDailyClaims(map[int32]bool{})
	s.SetVersion(s.GetVersion() + 1)
}

// advance 按区服时间累计修为，限制离线收益并避免时钟回退造成重复结算。
func (s *State) advance(stamp int64, rule *glconf.CultivationRuleCfg, realm *glconf.CultivationRealmCfg) bool {
	elapsed := stamp - s.GetUpdated()
	if elapsed <= 0 {
		return false
	}
	elapsed = min(elapsed, int64(rule.GetOfflineSeconds())*1000)
	s.SetProgress(min(float64(realm.GetRequired()), s.GetProgress()+float64(elapsed)*float64(realm.GetPerMinute())/60000))
	s.SetUpdated(stamp)
	return true
}

// increment 同步累计每日和终身玩法指标。
func (s *State) increment(goal string) {
	for _, counts := range []map[string]int32{s.GetDaily(), s.GetLifetime()} {
		if counts[goal] < math.MaxInt32 {
			counts[goal]++
		}
	}
}

// taskState 按任务周期计算实际进度和领取状态。
func (s *State) taskState(task *glconf.JourneyTaskCfg) *pb.JourneyTaskState {
	counts, claims := s.GetLifetime(), s.GetClaims()
	if task.GetCategory() == 1 {
		counts, claims = s.GetDaily(), s.GetDailyClaims()
	}
	return &pb.JourneyTaskState{Id: task.GetCfgID(), Progress: min(counts[task.GetGoal()], task.GetTarget()), Claimed: claims[task.GetCfgID()]}
}

// operate 校验并执行一次服丹、突破或任务领奖。
func (s *State) operate(req *pb.JourneyReq, realm *glconf.CultivationRealmCfg) pb_common.ErrCode {
	target := req.GetTarget()
	switch req.GetAction() {
	case pb.JourneyAction_JOURNEY_USE_PILL:
		p := glconf.GetCultivationPillCfgNoErr(target)
		if p == nil || p.GetGain() <= 0 {
			return pb_common.ErrCode_CONFIG_UNAVAILABLE
		}
		if realm.GetNextID() == 0 || s.GetProgress() >= float64(realm.GetRequired()) {
			return pb_common.ErrCode_INVALID_ITEM_STATE
		}
		pills := s.GetPills()
		if pills[target] <= 0 {
			return pb_common.ErrCode_ITEM_NOT_OWNED
		}
		pills[target]--
		s.SetProgress(min(float64(realm.GetRequired()), s.GetProgress()+float64(p.GetGain())))
		s.increment("pills")
	case pb.JourneyAction_JOURNEY_BREAKTHROUGH:
		next := realm.GetNextID()
		if next == 0 || s.GetProgress() < float64(realm.GetRequired()) {
			return pb_common.ErrCode_INVALID_ITEM_STATE
		}
		if glconf.GetCultivationRealmCfgNoErr(next) == nil {
			return pb_common.ErrCode_CONFIG_UNAVAILABLE
		}
		s.SetRealmID(next)
		s.SetProgress(0)
		s.increment("breakthroughs")
	case pb.JourneyAction_JOURNEY_CLAIM_TASK:
		return s.claim(target)
	default:
		return pb_common.ErrCode_PARAM
	}
	return pb_common.ErrCode_OK
}

// claim 原子检查任务与奖励配置，发放丹药并记录领取状态。
func (s *State) claim(id int32) pb_common.ErrCode {
	task := glconf.GetJourneyTaskCfgNoErr(id)
	if task == nil || (task.GetCategory() != 1 && task.GetCategory() != 2) || task.GetTarget() <= 0 {
		return pb_common.ErrCode_PARAM
	}
	state := s.taskState(task)
	if state.GetClaimed() {
		return pb_common.ErrCode_ACTV_REWARD_ALREADY_CLAIMED
	}
	if state.GetProgress() < task.GetTarget() {
		return pb_common.ErrCode_ACTV_REWARD_NOT_READY
	}
	pills := s.GetPills()
	item, count := task.GetPillID(), task.GetRewardCount()
	if glconf.GetCultivationPillCfgNoErr(item) == nil || count <= 0 || pills[item] > math.MaxInt32-count {
		return pb_common.ErrCode_CONFIG_UNAVAILABLE
	}
	claims := s.GetClaims()
	if task.GetCategory() == 1 {
		claims = s.GetDailyClaims()
	}
	pills[item] += count
	claims[id] = true
	return pb_common.ErrCode_OK
}
