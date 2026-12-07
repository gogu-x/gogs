package cultivation

import (
	"time"

	"github.com/gogu-x/gogs/glconf"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
	"github.com/gogu-x/tree/tlog"
)

// Settle 初始化修炼存档并结算离线修为，每次修炼请求在校验前调用；修炼配置缺失时返回 CONFIG_UNAVAILABLE。
func Settle(p Player, now time.Time) pb_common.ErrCode {
	rule := Rule()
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
		m = New(initial.GetCfgID(), stamp)
		p.SetCultivationMgr(m)
		p.MarkDirty()
		tlog.Log.Info("[cultivation/Settle] 初始化修炼存档, realm=%v pid=%v", m.GetRealmID(), p.GetUID())
	}
	realm := CurrentRealm(m)
	if realm == nil {
		return pb_common.ErrCode_CONFIG_UNAVAILABLE
	}
	// 时钟回退时不结算，离线收益按配置封顶
	if elapsed := stamp - m.GetUpdated(); elapsed > 0 {
		elapsed = min(elapsed, int64(rule.GetOfflineSeconds())*1000)
		gain := float64(elapsed) * float64(realm.GetPerMinute()) / 60000
		m.SetProgress(min(float64(realm.GetRequired()), m.GetProgress()+gain))
		m.SetUpdated(stamp)
		p.MarkDirty()
	}
	return pb_common.ErrCode_OK
}

// UsePill 从公共资源扣除一枚丹药并增加修为，调用前须由 ctl 完成校验。
func UsePill(p Player, pillID int32) {
	m := p.GetCultivationMgr()
	before := m.GetProgress()
	p.GetAssetMgr().Del(uint64(pillID), 1)
	gain := float64(glconf.GetCultivationPillCfgNoErr(pillID).GetGain())
	m.SetProgress(min(float64(CurrentRealm(m).GetRequired()), before+gain))
	p.MarkDirty()
	tlog.Log.Info("[cultivation/UsePill] 服用丹药, pill=%v before=%v after=%v pid=%v", pillID, before, m.GetProgress(), p.GetUID())
}

// Breakthrough 突破到下一境界并清空修为，调用前须由 ctl 完成校验。
func Breakthrough(p Player) {
	m := p.GetCultivationMgr()
	before := m.GetRealmID()
	m.SetRealmID(CurrentRealm(m).GetNextID())
	m.SetProgress(0)
	p.MarkDirty()
	tlog.Log.Info("[cultivation/Breakthrough] 境界突破, before=%v after=%v pid=%v", before, m.GetRealmID(), p.GetUID())
}
