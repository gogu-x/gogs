package logic

import (
	"fmt"

	"github.com/gogu-x/gogs/game/play/internal/logic/asset"
	equipmentlogic "github.com/gogu-x/gogs/game/play/internal/logic/equipment"
	souljadelogic "github.com/gogu-x/gogs/game/play/internal/logic/souljade"
	talentlogic "github.com/gogu-x/gogs/game/play/internal/logic/talent"
	"github.com/gogu-x/gogs/game/play/internal/player"
	"github.com/gogu-x/gogs/game/play/internal/player/attr"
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
		AssetMgr:     asset.New(),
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
	RebuildAttrs(p)
	p.MarkDirty()
	return p
}

// RebuildAttrs 按装备、魂玉、天赋的当前数据重建属性词条管理器，玩家数据加载后调用。
func RebuildAttrs(p *player.Player) {
	p.AttrMgr = attr.New()
	equipmentlogic.RebuildAttrs(p)
	souljadelogic.RebuildAttrs(p)
	talentlogic.RebuildAttrs(p)
}
