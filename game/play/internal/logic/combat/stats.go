package combat

import (
	battleengine "github.com/gogu-x/gogs/battle/battle"
	"github.com/gogu-x/gogs/game/play/internal/player"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
	"github.com/gogu-x/tree/tlog"
)

// RoleStats 根据当前角色快照和战斗配置计算最终战斗属性。
func RoleStats(p *player.Player) (*pb_common.RoleCombatStatsData, pb_common.ErrCode) {
	snapshot, code := BuildRole(p)
	if code != pb_common.ErrCode_OK {
		tlog.Log.Error("[combat/RoleStats] 组装角色快照失败, pid=%v code=%v", p.GetUID(), code)
		return nil, code
	}
	attributes, err := battleengine.NewDefaultConfigCompiler().CalculateRoleAttributes(snapshot)
	if err != nil {
		tlog.Log.Error("[combat/RoleStats] 计算战斗属性失败, pid=%v err=%v", p.GetUID(), err)
		return nil, pb_common.ErrCode_CONFIG_UNAVAILABLE
	}
	return &pb_common.RoleCombatStatsData{
		RoleId: snapshot.GetRoleId(), MaxHp: attributes.GetMaxHP(), Attack: attributes.GetAttack(),
		Defense: attributes.GetDefense(), Speed: attributes.GetSpeed(),
	}, pb_common.ErrCode_OK
}
