//go:generate deepcopy-gen

package player

import (
	"fmt"
	"github.com/gogu-x/gogs/game/play/internal/player/journey"

	"github.com/gogu-x/gogs/game/play/internal/player/asset"
	"github.com/gogu-x/gogs/game/play/internal/player/bag"
	"github.com/gogu-x/gogs/game/play/internal/player/cardgroup"
	"github.com/gogu-x/gogs/game/play/internal/player/equipment"
	"github.com/gogu-x/gogs/game/play/internal/player/role"
	"github.com/gogu-x/gogs/game/play/internal/player/shop"
	"github.com/gogu-x/gogs/game/play/internal/player/souljade"
	"github.com/gogu-x/gogs/game/play/internal/player/talent"
	"github.com/gogu-x/gogs/game/play/internal/player/tower"
	"github.com/gogu-x/gogs/glconf"
	"github.com/gogu-x/tree/tlog"
)

// Player 保存玩家持久化数据和运行期各模块数据。
// +deepcopy-gen=true
type Player struct {
	UID     uint64 `bson:"_id"`      // 玩家唯一 ID。
	Name    string `bson:"name"`     // 玩家名称。
	Level   uint32 `bson:"level"`    // 玩家等级。
	State   int    `bson:"state"`    // 玩家状态。
	GuildID uint64 `bson:"guild_id"` // 所属联盟编号，0 表示无联盟。

	Journey      *journey.State `bson:"journey"`    // 修炼、丹药和仙途任务存档。
	AssetMgr     *asset.Mgr     `bson:"asset"`      // 资产模块数据。
	BagMgr       *bag.Mgr       `bson:"bag"`        // 背包模块数据。
	CardGroupMgr *cardgroup.Mgr `bson:"card_group"` // 卡组模块数据。
	RoleMgr      *role.Mgr      `bson:"role"`       // 角色模块数据。
	EquipmentMgr *equipment.Mgr `bson:"equipment"`  // 装备模块数据。
	SoulJadeMgr  *souljade.Mgr  `bson:"soul_jade"`  // Owned soul jades and slot assignments.
	TalentMgr    *talent.Mgr    `bson:"talent"`     // Learned talent state.
	ShopMgr      *shop.Mgr      `bson:"shop"`       // 商店模块数据。
	TowerMgr     *tower.Mgr     `bson:"tower"`      // 塔模块数据。
	TestMsgMap   map[int]int32  `bson:"-"`          // 测试期间使用的临时消息数据。

	Dirty    bool   // 玩家数据是否需要存盘。
	revision uint64 // 内存版本号，不写入玩家文档。
}

// NewPlayerData 创建玩家数据，不自动发放装备或养成内容。
func NewPlayerData(uid uint64) *Player {
	player := &Player{
		UID:          uid,
		AssetMgr:     &asset.Mgr{},
		BagMgr:       &bag.Mgr{},
		CardGroupMgr: cardgroup.New(),
		RoleMgr:      role.New(),
		EquipmentMgr: equipment.New(),
		SoulJadeMgr:  souljade.NewEmpty(),
		TalentMgr:    talent.New(),
		ShopMgr:      &shop.Mgr{},
		TowerMgr:     tower.NewTowerMgr(),
	}
	if config := glconf.GetValidPlayerInitRole(1); config != nil {
		player.GetRoleMgr().SetCharacter(&role.Role{
			ID: fmt.Sprintf("%d-role", uid), ConfigID: config.GetRoleConfigID(),
			Level: config.GetLevel(), Star: config.GetStar(), Breakthrough: config.GetBreakthrough(),
		})
		tlog.Log.Info("[player/NewPlayerData] 创建初始角色, roleConfig=%v pid=%v", config.GetRoleConfigID(), uid)
	} else {
		tlog.Log.Error("[player/NewPlayerData] 初始角色配置不可用, pid=%v", uid)
	}
	player.MarkDirty()
	return player
}

// MarkDirty 标记玩家数据已修改，并递增内存版本号。
func (p *Player) MarkDirty() {
	if p == nil {
		return
	}
	p.SetDirty(true)
}

// Revision 返回玩家数据的内存版本号。
func (p *Player) Revision() uint64 {
	if p == nil {
		return 0
	}
	return p.revision
}

// IsDirty 返回玩家数据是否需要存盘。
func (p *Player) IsDirty() bool {
	return p != nil && p.Dirty
}

// SetDirty 更新玩家数据的存盘标记。
func (p *Player) SetDirty(dirty bool) {
	if p == nil {
		return
	}
	if dirty {
		p.revision++
	}
	p.Dirty = dirty
}

// GetUID 返回玩家唯一编号。
func (p *Player) GetUID() uint64 {
	if p == nil {
		return 0
	}
	return p.UID
}

// GetGuildID 返回玩家存档中的联盟编号。
func (p *Player) GetGuildID() uint64 {
	if p == nil {
		return 0
	}
	return p.GuildID
}

// SetGuildID 更新玩家的联盟编号，发生变化时标记存盘。
func (p *Player) SetGuildID(guildID uint64) bool {
	if p == nil || p.GetGuildID() == guildID {
		return false
	}
	p.GuildID = guildID
	p.MarkDirty()
	return true
}

// GetRoleMgr 返回玩家角色模块。
func (p *Player) GetRoleMgr() *role.Mgr {
	if p == nil {
		return nil
	}
	return p.RoleMgr
}

// GetEquipmentMgr 返回玩家装备模块。
func (p *Player) GetEquipmentMgr() *equipment.Mgr {
	if p == nil {
		return nil
	}
	return p.EquipmentMgr
}

// GetTowerMgr 返回玩家爬塔模块。
func (p *Player) GetTowerMgr() *tower.Mgr {
	if p == nil {
		return nil
	}
	return p.TowerMgr
}

// GetSoulJadeMgr returns the owned soul jade module.
func (p *Player) GetSoulJadeMgr() *souljade.Mgr {
	if p == nil {
		return nil
	}
	return p.SoulJadeMgr
}

// GetTalentMgr returns the owned talent module.
func (p *Player) GetTalentMgr() *talent.Mgr {
	if p == nil {
		return nil
	}
	return p.TalentMgr
}

// GetAssetMgr 返回玩家普通资源模块。
func (p *Player) GetAssetMgr() *asset.Mgr {
	if p == nil {
		return nil
	}
	return p.AssetMgr
}

// SetAssetMgr 更新玩家普通资源模块。
func (p *Player) SetAssetMgr(mgr *asset.Mgr) { p.AssetMgr = mgr }

// GetJourney 获取当前玩家的修炼存档。
func (p *Player) GetJourney() *journey.State { return p.Journey }

// SetJourney 设置首次初始化的修炼存档。
func (p *Player) SetJourney(state *journey.State) { p.Journey = state }
