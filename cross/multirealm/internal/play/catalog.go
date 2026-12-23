package play

import (
	"sort"

	"github.com/gogu-x/gogs/glconf"
	"github.com/gogu-x/gogs/pb/cspb/pb_battle"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
)

type mapPointSpec struct {
	pointID        int32
	x              int32
	y              int32
	kind           string
	monsterGroupID int32
	monsterID      int32
	rewardID       int32
	rewardCount    int64
	name           string
}

// isChest 判断该点位是否为需要手动开启的秘藏宝箱。
func (p *mapPointSpec) isChest() bool {
	return p != nil && p.kind == "chest"
}

// isBoss 判断该点位是否为区域首领。
func (p *mapPointSpec) isBoss() bool {
	return p != nil && p.kind == "boss"
}

// within 用平方距离判定当前点位是否落在以 (cx, cy) 为圆心、radius 为半径的范围内。
func (p *mapPointSpec) within(cx, cy, radius int32) bool {
	dx := int64(p.x - cx)
	dy := int64(p.y - cy)
	r := int64(radius)
	return dx*dx+dy*dy <= r*r
}

type realmLayoutSpec struct {
	realmID       string
	centerX       int32
	centerY       int32
	initialRadius int32
	revealRadius  int32
	chestRadius   int32
	minRealmID    int32
	orderedIDs    []int32
	points        map[int32]*mapPointSpec
}

// validCoord 检查秘境点位及中心坐标是否处于 [0, 1024] 合法范围内。
func validCoord(x, y int32) bool {
	return x >= 0 && x <= 1024 && y >= 0 && y <= 1024
}

// resolveMapLayout 从已加载的 RealmMapCfg 与 RealmPointCfg 解析指定秘境的布局及点位定义；
// 若进程未加载到有效秘境配置表，返回 CONFIG_UNAVAILABLE，避免静默创建无怪空地图。
func resolveMapLayout(realmID string) (*realmLayoutSpec, pb_common.ErrCode) {
	if realmID == "" {
		return nil, pb_common.ErrCode_INVALID_CROSS_REQUEST
	}
	allMaps := glconf.GetAllRealmMapCfg()
	if len(allMaps) == 0 {
		return nil, pb_common.ErrCode_CONFIG_UNAVAILABLE
	}
	var cfg *glconf.RealmMapCfg
	for _, row := range allMaps {
		if row.GetRealmID() == realmID {
			if cfg != nil {
				return nil, pb_common.ErrCode_CONFIG_UNAVAILABLE
			}
			cfg = row
		}
	}
	if cfg == nil {
		return nil, pb_common.ErrCode_PARAM
	}
	if cfg.LayoutID <= 0 || cfg.MinRealmID < 0 || !validCoord(cfg.CenterX, cfg.CenterY) ||
		cfg.InitialRadius <= 0 || cfg.RevealRadius <= 0 || cfg.ChestRadius <= 0 {
		return nil, pb_common.ErrCode_CONFIG_UNAVAILABLE
	}
	points := make(map[int32]*mapPointSpec)
	var ids []int32
	hasInitialMonster := false
	for _, row := range glconf.GetAllRealmPointCfg() {
		if row.GetLayoutID() != cfg.LayoutID {
			continue
		}
		if row.PointID <= 0 || !validCoord(row.X, row.Y) || points[row.PointID] != nil {
			return nil, pb_common.ErrCode_CONFIG_UNAVAILABLE
		}
		spec := &mapPointSpec{
			pointID:        row.PointID,
			x:              row.X,
			y:              row.Y,
			kind:           row.Kind,
			monsterGroupID: row.MonsterGroupID,
			rewardID:       row.RewardID,
			rewardCount:    row.Count,
			name:           row.Name,
		}
		switch row.Kind {
		case "chest":
			if row.MonsterGroupID != 0 || row.RewardID <= 0 || row.Count <= 0 {
				return nil, pb_common.ErrCode_CONFIG_UNAVAILABLE
			}
		case "monster", "boss":
			if row.MonsterGroupID <= 0 {
				return nil, pb_common.ErrCode_CONFIG_UNAVAILABLE
			}
			members, err := glconf.GetBattleMonsterMembers(row.MonsterGroupID)
			if err != nil {
				return nil, pb_common.ErrCode_CONFIG_UNAVAILABLE
			}
			for _, m := range members {
				if m.GetError() != nil || glconf.GetBattleMonsterCfgNoErr(m.GetID()) == nil {
					return nil, pb_common.ErrCode_CONFIG_UNAVAILABLE
				}
				if m.GetPosition() == 1 {
					spec.monsterID = m.GetID()
				}
			}
			if spec.monsterID <= 0 {
				return nil, pb_common.ErrCode_CONFIG_UNAVAILABLE
			}
			if spec.within(cfg.CenterX, cfg.CenterY, cfg.InitialRadius) {
				hasInitialMonster = true
			}
		default:
			return nil, pb_common.ErrCode_CONFIG_UNAVAILABLE
		}
		points[row.PointID] = spec
		ids = append(ids, row.PointID)
	}
	if !hasInitialMonster {
		return nil, pb_common.ErrCode_CONFIG_UNAVAILABLE
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return &realmLayoutSpec{
		realmID:       realmID,
		centerX:       cfg.CenterX,
		centerY:       cfg.CenterY,
		initialRadius: cfg.InitialRadius,
		revealRadius:  cfg.RevealRadius,
		chestRadius:   cfg.ChestRadius,
		minRealmID:    cfg.MinRealmID,
		orderedIDs:    ids,
		points:        points,
	}, pb_common.ErrCode_OK
}

// ValidateEntry 在建房或进队前校验秘境配置可用性及参战角色境界门槛。
func ValidateEntry(realmID string, role *pb_battle.Role) pb_common.ErrCode {
	layout, code := resolveMapLayout(realmID)
	if code != pb_common.ErrCode_OK || layout == nil {
		return code
	}
	if layout.minRealmID > 0 && role.GetCultivationRealmId() < layout.minRealmID {
		return pb_common.ErrCode_INVALID_BATTLE_REQUEST
	}
	return pb_common.ErrCode_OK
}
