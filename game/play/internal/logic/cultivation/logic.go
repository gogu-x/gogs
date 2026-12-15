package cultivation

import (
	"time"

	"github.com/gogu-x/gogs/def"
	"github.com/gogu-x/gogs/game/play/internal/logic/task"
	"github.com/gogu-x/gogs/game/play/internal/player"
	"github.com/gogu-x/gogs/game/play/internal/player/cultivation"
	"github.com/gogu-x/gogs/glconf"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
	"github.com/gogu-x/tree/tlog"
)

// Settle 初始化修炼存档并结算离线修为，每次修炼请求在校验前调用；修炼配置缺失时返回 CONFIG_UNAVAILABLE。
func Settle(p *player.Player, now time.Time) pb_common.ErrCode {
	rule := cultivationRule()
	if rule == nil {
		return pb_common.ErrCode_CONFIG_UNAVAILABLE
	}
	stamp := now.UnixMilli()
	m := p.GetCultivationMgr()
	if m == nil {
		initial := glconf.GetCultivationRealmCfgNoErr(rule.GetInitialRealm())
		if initial == nil {
			return pb_common.ErrCode_CONFIG_UNAVAILABLE
		}
		m = cultivation.New(initial.GetCfgID(), stamp)
		p.SetCultivationMgr(m)
		p.MarkDirty()
		tlog.Log.Info("[cultivation/Settle] 初始化修炼存档, realm=%v pid=%v", m.GetRealmID(), p.GetUID())
	}
	realm := currentRealm(m.GetRealmID())
	if realm == nil {
		return pb_common.ErrCode_CONFIG_UNAVAILABLE
	}
	if elapsed := stamp - m.GetUpdated(); elapsed > 0 {
		elapsed = min(elapsed, int64(rule.GetOfflineSeconds())*1000)
		gain := float64(elapsed) * float64(realm.GetPerMinute()) / 60000
		m.ApplySettlement(min(float64(realm.GetRequired()), m.GetProgress()+gain), stamp)
		p.MarkDirty()
	}
	return pb_common.ErrCode_OK
}

// UsePill 从公共资源扣除一枚丹药并增加修为。
func UsePill(p *player.Player, pillID int32, now time.Time) pb_common.ErrCode {
	if code := Settle(p, now); code != pb_common.ErrCode_OK {
		return code
	}
	pill := glconf.GetCultivationPillCfgNoErr(pillID)
	if pill == nil || pill.GetGain() <= 0 {
		return pb_common.ErrCode_CONFIG_UNAVAILABLE
	}
	m := p.GetCultivationMgr()
	realm := currentRealm(m.GetRealmID())
	before, required := m.GetProgress(), float64(realm.GetRequired())
	if realm.GetNextID() == 0 || before >= required {
		return pb_common.ErrCode_INVALID_ITEM_STATE
	}
	assets := p.GetAssetMgr()
	if assets.Get(uint64(pillID)) <= 0 {
		return pb_common.ErrCode_ITEM_NOT_OWNED
	}
	assets.Del(uint64(pillID), 1)
	m.SetProgress(min(required, before+float64(pill.GetGain())))
	p.MarkDirty()
	task.Publish(p, task.Event{Goal: def.TaskUsePill, Count: 1, Param: int64(pillID)})
	tlog.Log.Info("[cultivation/UsePill] 服用丹药, pill=%v before=%v after=%v pid=%v", pillID, before, m.GetProgress(), p.GetUID())
	return pb_common.ErrCode_OK
}

// Breakthrough 突破到下一境界并清空修为。
func Breakthrough(p *player.Player, now time.Time) pb_common.ErrCode {
	if code := Settle(p, now); code != pb_common.ErrCode_OK {
		return code
	}
	m := p.GetCultivationMgr()
	realm := currentRealm(m.GetRealmID())
	next := realm.GetNextID()
	if next == 0 || m.GetProgress() < float64(realm.GetRequired()) {
		return pb_common.ErrCode_INVALID_ITEM_STATE
	}
	if glconf.GetCultivationRealmCfgNoErr(next) == nil {
		return pb_common.ErrCode_CONFIG_UNAVAILABLE
	}
	before := m.GetRealmID()
	m.AdvanceRealm(next)
	p.MarkDirty()
	task.Publish(p, task.Event{Goal: def.TaskBreakthrough, Count: 1})
	tlog.Log.Info("[cultivation/Breakthrough] 境界突破, before=%v after=%v pid=%v", before, m.GetRealmID(), p.GetUID())
	return pb_common.ErrCode_OK
}
