// Package realm 负责秘境的可见范围、指定怪物挑战与一次性秘藏。
package realm

import (
	"sort"

	"github.com/gogu-x/gogs/game/play/internal/logic/assets"
	"github.com/gogu-x/gogs/game/play/internal/player"
	"github.com/gogu-x/gogs/game/play/internal/player/asset"
	"github.com/gogu-x/gogs/glconf"
	"github.com/gogu-x/gogs/pb/cspb/pb_battle"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
)

// layout 只引用当前入口的内存配置。布局可共享，探索记录始终按入口隔离。
type layout struct {
	*glconf.RealmMapCfg
	points map[int32]*point
}

type point struct {
	*glconf.RealmPointCfg
	monsterID int32
	reward    *glconf.ItemCfg
}

// isChest 按点位类型区分手动开启的宝箱与胜利自动发奖的战斗点。
func (pt *point) isChest() bool {
	return pt.Kind == "chest"
}

// catalog 在单次请求内复用入口索引和同布局的点位，不跨请求缓存热更配置。
type catalog struct {
	entries map[string]*glconf.RealmMapCfg
	rows    []*glconf.RealmPointCfg
	layouts map[int32]map[int32]*point
}

// newCatalog 读取一次入口表与点位表，重复入口标记为无效。
func newCatalog() *catalog {
	rows := glconf.GetAllRealmMapCfg()
	c := &catalog{
		entries: make(map[string]*glconf.RealmMapCfg, len(rows)),
		rows:    glconf.GetAllRealmPointCfg(),
		layouts: make(map[int32]map[int32]*point),
	}
	for _, row := range rows {
		id := row.GetRealmID()
		if _, exists := c.entries[id]; exists {
			c.entries[id] = nil
			continue
		}
		c.entries[id] = row
	}
	return c
}

// validPosition 检查以左上角为原点的地图坐标。
func validPosition(x, y int32) bool {
	return x >= 0 && x <= 1024 && y >= 0 && y <= 1024
}

// validReward 校验物品引用和数量，实例类奖励沿用发奖模块的数量上限。
func validReward(item *glconf.ItemCfg, count int64) bool {
	if item.GetCfgID() <= 0 || count <= 0 {
		return false
	}
	switch item.GetType() {
	case asset.ItemTypeNormal:
		return true
	case asset.ItemTypeEquipment:
		return count <= assets.MaxRewardInstances && glconf.GetBattleEquipCfgNoErr(item.GetCfgID()) != nil
	case asset.ItemTypeSoulJade:
		return count <= assets.MaxRewardInstances && glconf.GetSoulJadeCfgNoErr(item.GetCfgID()) != nil
	default:
		return false
	}
}

// resolvePoint 校验点类型和引用。主怪按战斗编译器实际使用的站位选取，不依赖数组顺序。
func resolvePoint(cfg *glconf.RealmPointCfg) *point {
	if cfg.PointID <= 0 || !validPosition(cfg.X, cfg.Y) {
		return nil
	}
	pt := &point{RealmPointCfg: cfg}
	// 旧版战斗点的奖励编号和数量均为零，宝箱始终需要配置奖励。
	if pt.isChest() || cfg.RewardID != 0 || cfg.Count != 0 {
		pt.reward = glconf.GetItemCfgNoErr(cfg.RewardID)
		if !validReward(pt.reward, cfg.Count) {
			return nil
		}
	}
	switch cfg.Kind {
	case "chest":
		if cfg.MonsterGroupID != 0 {
			return nil
		}
		return pt
	case "monster", "boss":
		if cfg.MonsterGroupID <= 0 {
			return nil
		}
		members, err := glconf.GetBattleMonsterMembers(cfg.MonsterGroupID)
		if err != nil {
			return nil
		}
		for _, member := range members {
			if member.GetError() != nil || glconf.GetBattleMonsterCfgNoErr(member.GetID()) == nil {
				return nil
			}
			if member.GetPosition() == 1 {
				pt.monsterID = member.GetID()
			}
		}
		if pt.monsterID > 0 {
			return pt
		}
	}
	return nil
}

// points 每个布局只解析一次怪物组和奖励，拒绝重复点号与无效引用。
func (c *catalog) points(layoutID int32) map[int32]*point {
	if points, ok := c.layouts[layoutID]; ok {
		return points
	}
	points := make(map[int32]*point)
	for _, row := range c.rows {
		if row.GetLayoutID() != layoutID {
			continue
		}
		pt := resolvePoint(row)
		if pt == nil || points[row.PointID] != nil {
			points = nil
			break
		}
		points[row.PointID] = pt
	}
	c.layouts[layoutID] = points
	return points
}

// lookup 校验指定入口配置与起点可达性，不根据玩家当前状态过滤已开始的战斗。
func (c *catalog) lookup(id string) (*layout, pb_common.ErrCode) {
	if id == "" {
		return nil, pb_common.ErrCode_PARAM
	}
	cfg, exists := c.entries[id]
	if !exists && len(c.entries) != 0 {
		return nil, pb_common.ErrCode_PARAM
	}
	if cfg == nil || cfg.LayoutID <= 0 || !validPosition(cfg.CenterX, cfg.CenterY) ||
		cfg.InitialRadius <= 0 || cfg.RevealRadius <= 0 || cfg.ChestRadius <= 0 {
		return nil, pb_common.ErrCode_CONFIG_UNAVAILABLE
	}
	points := c.points(cfg.LayoutID)
	for _, pt := range points {
		if !pt.isChest() && pt.within(cfg.CenterX, cfg.CenterY, cfg.InitialRadius) {
			return &layout{RealmMapCfg: cfg, points: points}, pb_common.ErrCode_OK
		}
	}
	return nil, pb_common.ErrCode_CONFIG_UNAVAILABLE
}

// accessibleLayout 使用玩家当前境界和指定入口的首领击杀记录校验世界地图门槛。
// 查询、开战、领箱共用此入口。已受理战斗按开战时的资格结算，不再校验当前境界。
func (c *catalog) accessibleLayout(p *player.Player, id string) (*layout, pb_common.ErrCode) {
	m, code := c.lookup(id)
	if code != pb_common.ErrCode_OK {
		return nil, code
	}
	if m.MinRealmID < 0 || m.RequireBossRealmID == id {
		return nil, pb_common.ErrCode_CONFIG_UNAVAILABLE
	}
	if m.MinRealmID > 0 && p.GetCultivationMgr().GetRealmID() < m.MinRealmID {
		return nil, pb_common.ErrCode_INVALID_BATTLE_REQUEST
	}
	if m.RequireBossRealmID == "" {
		return m, pb_common.ErrCode_OK
	}
	required, code := c.lookup(m.RequireBossRealmID)
	if code != pb_common.ErrCode_OK {
		return nil, pb_common.ErrCode_CONFIG_UNAVAILABLE
	}
	progress := p.GetRealmProgress(required.RealmID)
	hasBoss := false
	for _, pt := range required.points {
		if pt.Kind == "boss" {
			hasBoss = true
			if progress.Cleared[pt.PointID] {
				return m, pb_common.ErrCode_OK
			}
		}
	}
	if !hasBoss {
		return nil, pb_common.ErrCode_CONFIG_UNAVAILABLE
	}
	return nil, pb_common.ErrCode_INVALID_BATTLE_REQUEST
}

// within 用平方距离判断点是否在揭雾半径内，避免浮点边界差异。
func (pt *point) within(x, y, radius int32) bool {
	dx, dy := int64(pt.X-x), int64(pt.Y-y)
	return dx*dx+dy*dy <= int64(radius)*int64(radius)
}

// visible 查询、开战和开箱共享同一可见性判定。只有击杀可以揭开宝箱，宝箱不能继续驱散迷雾。
func (m *layout) visible(pt *point, progress *player.RealmProgress) bool {
	radius := m.RevealRadius
	if pt.isChest() {
		if progress.Claimed[pt.PointID] {
			return false
		}
		radius = m.ChestRadius
	} else if pt.within(m.CenterX, m.CenterY, m.InitialRadius) {
		return true
	}
	for id, cleared := range progress.Cleared {
		src := m.points[id]
		if cleared && src != nil && !src.isChest() && pt.within(src.X, src.Y, radius) {
			return true
		}
	}
	return false
}

// monsterCounts 内外图按同一规则统计有效怪物与首领，忽略已从布局移除的旧点位。
func (m *layout) monsterCounts(progress *player.RealmProgress) (cleared, total int32) {
	for _, pt := range m.points {
		if !pt.isChest() {
			total++
			if progress.Cleared[pt.PointID] {
				cleared++
			}
		}
	}
	return cleared, total
}

// snapshot 按稳定点号下发可见点。击杀点保留坐标用于重建迷雾，已领宝箱不再下发。
func (m *layout) snapshot(p *player.Player) *pb_battle.RealmMapAck {
	progress := p.GetRealmProgress(m.RealmID)
	ack := &pb_battle.RealmMapAck{
		RealmId: m.RealmID, CenterX: m.CenterX, CenterY: m.CenterY,
		InitialRadius: m.InitialRadius, RevealRadius: m.RevealRadius,
	}
	ack.ClearedMonsters, ack.TotalMonsters = m.monsterCounts(progress)
	for _, pt := range m.points {
		cleared := !pt.isChest() && progress.Cleared[pt.PointID]
		if !cleared && !m.visible(pt, progress) {
			continue
		}
		ack.Points = append(ack.Points, &pb_battle.RealmMapPoint{
			Id: pt.PointID, X: pt.X, Y: pt.Y, Name: pt.Name, MonsterId: pt.monsterID, Cleared: cleared,
			Boss: pt.Kind == "boss", Chest: pt.isChest(), RewardId: pt.RewardID, RewardCount: pt.Count,
		})
	}
	sort.Slice(ack.Points, func(i, j int) bool { return ack.Points[i].Id < ack.Points[j].Id })
	return ack
}

// Map 返回当前玩家在指定入口的探索进度，查询本身不创建存档。
func Map(p *player.Player, id string) *pb_battle.RealmMapAck {
	m, code := newCatalog().accessibleLayout(p, id)
	if code != pb_common.ErrCode_OK {
		return &pb_battle.RealmMapAck{RealmId: id, Code: code}
	}
	return m.snapshot(p)
}

// Overview 按配置顺序下发入口解锁状态与可进入地图的击杀计数，不暴露点位、怪物和奖励。
func Overview(p *player.Player) *pb_battle.RealmMapAck {
	c := newCatalog()
	if len(c.entries) == 0 {
		return &pb_battle.RealmMapAck{Code: pb_common.ErrCode_CONFIG_UNAVAILABLE}
	}
	ack := &pb_battle.RealmMapAck{}
	for id := range c.entries {
		m, code := c.accessibleLayout(p, id)
		entry := &pb_battle.RealmEntryProgress{RealmId: id}
		if code == pb_common.ErrCode_OK {
			entry.Unlocked = true
			entry.ClearedMonsters, entry.TotalMonsters = m.monsterCounts(p.GetRealmProgress(id))
		} else if code != pb_common.ErrCode_INVALID_BATTLE_REQUEST {
			return &pb_battle.RealmMapAck{Code: pb_common.ErrCode_CONFIG_UNAVAILABLE}
		}
		ack.Entries = append(ack.Entries, entry)
	}
	sort.Slice(ack.Entries, func(i, j int) bool {
		return c.entries[ack.Entries[i].RealmId].CfgID < c.entries[ack.Entries[j].RealmId].CfgID
	})
	return ack
}
