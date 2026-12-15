//go:generate deepcopy-gen

package player

import (
	"github.com/gogu-x/gogs/game/play/internal/player/asset"
	"github.com/gogu-x/gogs/game/play/internal/player/attr"
	"github.com/gogu-x/gogs/game/play/internal/player/bag"
	"github.com/gogu-x/gogs/game/play/internal/player/cardgroup"
	"github.com/gogu-x/gogs/game/play/internal/player/cultivation"
	"github.com/gogu-x/gogs/game/play/internal/player/equipment"
	"github.com/gogu-x/gogs/game/play/internal/player/role"
	"github.com/gogu-x/gogs/game/play/internal/player/shop"
	"github.com/gogu-x/gogs/game/play/internal/player/souljade"
	"github.com/gogu-x/gogs/game/play/internal/player/talent"
	"github.com/gogu-x/gogs/game/play/internal/player/task"
	"github.com/gogu-x/gogs/game/play/internal/player/tower"
)

// Player 保存玩家持久化数据和运行期各模块数据。
// +deepcopy-gen=true
type Player struct {
	UID     uint64 `bson:"_id"`      // 玩家唯一 ID。
	Name    string `bson:"name"`     // 玩家名称。
	Level   uint32 `bson:"level"`    // 玩家等级。
	State   int    `bson:"state"`    // 玩家状态。
	GuildID uint64 `bson:"guild_id"` // 所属联盟编号，0 表示无联盟。

	LastLoginTime int64 `bson:"last_login_time"` // 最近一次登录的 Unix 时间戳（秒），登录任务据此判断同一自然日只计一次。

	CultivationMgr *cultivation.Mgr `bson:"cultivation"` // 修炼模块数据，首次修炼请求时初始化。
	TaskMgr        *task.Mgr        `bson:"task"`        // 主线、每日、每周任务存档，加载后由 task.Open 绑定到任务中心。
	AssetMgr       *asset.Mgr       `bson:"asset"`       // 资产模块数据。
	BagMgr         *bag.Mgr         `bson:"bag"`         // 背包模块数据。
	CardGroupMgr   *cardgroup.Mgr   `bson:"card_group"`  // 卡组模块数据。
	RoleMgr        *role.Mgr        `bson:"role"`        // 角色模块数据。
	EquipmentMgr   *equipment.Mgr   `bson:"equipment"`   // 装备模块数据。
	SoulJadeMgr    *souljade.Mgr    `bson:"soul_jade"`   // Owned soul jades and slot assignments.
	TalentMgr      *talent.Mgr      `bson:"talent"`      // Learned talent state.
	ShopMgr        *shop.Mgr        `bson:"shop"`        // 商店模块数据。
	TowerMgr       *tower.Mgr       `bson:"tower"`       // 塔模块数据。
	TestMsgMap     map[int]int32    `bson:"-"`           // 测试期间使用的临时消息数据。
	// +deepcopy-gen:reset
	AttrMgr *attr.Mgr `bson:"-"` // AttrMgr 按来源保存当前生效的属性词条，不存盘，加载时由 RebuildAttrs 重建，存盘快照中置空。
	// +deepcopy-gen:reset
	TaskCenter *task.Center `bson:"-"` // TaskCenter 是任务中心运行期数据，挂载全部任务系统组件，不存盘，加载时由 task.Open 重建，存盘快照中置空。

	Dirty    bool   // 玩家数据是否需要存盘。
	revision uint64 // 内存版本号，不写入玩家文档。
}

// GetAttrMgr 返回玩家属性词条管理器。
func (p *Player) GetAttrMgr() *attr.Mgr {
	if p == nil {
		return nil
	}
	return p.AttrMgr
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

// GetLastLoginTime 返回玩家最近一次登录的 Unix 时间戳（秒），从未登录时返回 0。
func (p *Player) GetLastLoginTime() int64 {
	if p == nil {
		return 0
	}
	return p.LastLoginTime
}

// SetLastLoginTime 记录玩家最近一次登录的 Unix 时间戳（秒），存盘标记由调用方负责。
func (p *Player) SetLastLoginTime(at int64) { p.LastLoginTime = at }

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

// GetCultivationMgr 返回玩家修炼模块，未初始化时返回 nil。
func (p *Player) GetCultivationMgr() *cultivation.Mgr {
	if p == nil {
		return nil
	}
	return p.CultivationMgr
}

// SetCultivationMgr 设置首次初始化的修炼模块。
func (p *Player) SetCultivationMgr(mgr *cultivation.Mgr) { p.CultivationMgr = mgr }

// GetTaskMgr 返回玩家任务模块，未初始化时返回 nil。
func (p *Player) GetTaskMgr() *task.Mgr {
	if p == nil {
		return nil
	}
	return p.TaskMgr
}

// SetTaskMgr 设置首次初始化的任务模块。
func (p *Player) SetTaskMgr(mgr *task.Mgr) { p.TaskMgr = mgr }

// GetTaskCenter 返回玩家任务中心，未打开时返回 nil。
func (p *Player) GetTaskCenter() *task.Center {
	if p == nil {
		return nil
	}
	return p.TaskCenter
}

// SetTaskCenter 设置玩家任务中心，由 task.Open 在加载后调用。
func (p *Player) SetTaskCenter(center *task.Center) { p.TaskCenter = center }
