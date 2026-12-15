package cultivation

import (
	"github.com/gogu-x/gogs/glconf"
)

// cultivationRule 返回通过校验的修炼规则，配置缺失或无效时返回 nil。
func cultivationRule() *glconf.CultivationRuleCfg {
	rule := glconf.GetCultivationRuleCfgNoErr(1)
	if rule == nil || rule.GetOfflineSeconds() <= 0 {
		return nil
	}
	return rule
}

// currentRealm 返回玩家当前境界配置，配置缺失或无效时返回 nil。
func currentRealm(realmID int32) *glconf.CultivationRealmCfg {
	realm := glconf.GetCultivationRealmCfgNoErr(realmID)
	if realm == nil || realm.GetRequired() < 0 || realm.GetPerMinute() < 0 {
		return nil
	}
	return realm
}
