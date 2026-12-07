package cultivation

import "github.com/gogu-x/gogs/glconf"

// Rule 返回通过校验的修炼规则，配置缺失或无效时返回 nil。
func Rule() *glconf.CultivationRuleCfg {
	rule := glconf.GetCultivationRuleCfgNoErr(1)
	if rule == nil || rule.GetOfflineSeconds() <= 0 {
		return nil
	}
	return rule
}

// CurrentRealm 返回玩家当前境界配置，配置缺失或无效时返回 nil。
func CurrentRealm(m *Mgr) *glconf.CultivationRealmCfg {
	realm := glconf.GetCultivationRealmCfgNoErr(m.GetRealmID())
	if realm == nil || realm.GetRequired() < 0 || realm.GetPerMinute() < 0 {
		return nil
	}
	return realm
}
