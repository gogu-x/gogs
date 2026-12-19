package logic

import (
	"fmt"

	"github.com/gogu-x/gogs/game/play/internal/logic/assets"
	talentlogic "github.com/gogu-x/gogs/game/play/internal/logic/talent"
	"github.com/gogu-x/gogs/game/play/internal/player"
	"github.com/gogu-x/gogs/game/play/internal/player/bag"
	"github.com/gogu-x/gogs/game/play/internal/player/cardgroup"
	"github.com/gogu-x/gogs/game/play/internal/player/equipment"
	"github.com/gogu-x/gogs/game/play/internal/player/role"
	"github.com/gogu-x/gogs/game/play/internal/player/shop"
	"github.com/gogu-x/gogs/game/play/internal/player/souljade"
	"github.com/gogu-x/gogs/game/play/internal/player/tower"
	"github.com/gogu-x/gogs/glconf"
	"github.com/gogu-x/tree/tlog"
)

// NewPlayerData 创建玩家数据，不自动发放装备或养成内容。
func NewPlayerData(uid uint64) *player.Player {
	p := &player.Player{
		UID:          uid,
		AssetMgr:     assets.New(),
		BagMgr:       &bag.Mgr{},
		CardGroupMgr: cardgroup.New(),
		RoleMgr:      role.New(),
		EquipmentMgr: equipment.New(),
		SoulJadeMgr:  souljade.NewEmpty(),
		TalentMgr:    talentlogic.New(),
		ShopMgr:      &shop.Mgr{},
		TowerMgr:     tower.NewTowerMgr(),
	}
	if config := glconf.GetValidPlayerInitRole(1); config != nil {
		p.GetRoleMgr().SetCharacter(&role.Role{
			ID: fmt.Sprintf("%d-role", uid), ConfigID: config.GetRoleConfigID(),
			Level: config.GetLevel(), Star: config.GetStar(), Breakthrough: config.GetBreakthrough(),
		})
		tlog.Log.Info("[player/NewPlayerData] 创建初始角色, roleConfig=%v pid=%v", config.GetRoleConfigID(), uid)
	} else {
		tlog.Log.Error("[player/NewPlayerData] 初始角色配置不可用, pid=%v", uid)
	}
	p.MarkDirty()
	return p
}
