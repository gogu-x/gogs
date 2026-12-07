package battleconfig

import (
	"fmt"
	"math"
	"sort"

	"github.com/gogu-x/gogs/battle/battle/internal/engine"
	"github.com/gogu-x/gogs/glconf"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
	common "github.com/gogu-x/gogs/pb/cspb/pb_common"
	"google.golang.org/protobuf/proto"
)

// BuildGrantRole 在私有角色副本上叠加装备或天赋的属性词条，复用开场的属性和技能编译流程。
func (c *Compiler) BuildGrantRole(role *pb.Role, grant *pb.BattleGrant) (*pb.Role, engine.UnitConfig, error) {
	var empty engine.UnitConfig
	if role == nil {
		return nil, empty, fmt.Errorf("缺少角色入场快照")
	}
	next := proto.Clone(role).(*pb.Role)
	switch grant.GetEffect().(type) {
	case *pb.BattleGrant_EquipConfigId:
		equip := glconf.GetBattleEquipCfgNoErr(grant.GetEquipConfigId())
		if equip == nil {
			return nil, empty, fmt.Errorf("缺少装备配置 %d", grant.GetEquipConfigId())
		}
		next.Equips = append(next.GetEquips(), &pb.RoleEquip{EquipId: grant.GetGrantId(), EquipConfigId: grant.GetEquipConfigId()})
		next.Buffs = addBuffs(next.GetBuffs(), glconf.GetBattleEquipBuffs(equip))
	case *pb.BattleGrant_TalentNodeId:
		cfg := glconf.GetTalentNodeCfgNoErr(grant.GetTalentNodeId())
		if cfg == nil {
			return nil, empty, fmt.Errorf("缺少天赋节点 %d", grant.GetTalentNodeId())
		}
		next.Buffs = addBuffs(next.GetBuffs(), glconf.ConfigBuffs(cfg.GetBuffs()))
	default:
		return nil, empty, fmt.Errorf("未知角色增益")
	}
	compiled, err := c.BuildJoinedRole(next)
	return next, compiled, err
}

// BuildGrantStatus 通过战斗状态表解析玩法发放的状态。
func (c *Compiler) BuildGrantStatus(id int32) (engine.StatusConfig, error) { return c.buildStatus(id) }

// addBuffs 把新增词条合并到角色已有的属性词条列表，返回按编号升序的新列表，数值溢出由属性计算拒绝。
func addBuffs(current []*common.BuffValue, extra map[int32]int64) []*common.BuffValue {
	totals := make(map[int32]int64, len(current)+len(extra))
	for _, buff := range current {
		totals[buff.GetBuffId()] += buff.GetValue()
	}
	for id, value := range extra {
		if value > 0 && totals[id] > math.MaxInt64-value {
			totals[id] = math.MaxInt64
			continue
		}
		totals[id] += value
	}
	ids := make([]int32, 0, len(totals))
	for id := range totals {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	result := make([]*common.BuffValue, 0, len(ids))
	for _, id := range ids {
		result = append(result, &common.BuffValue{BuffId: id, Value: totals[id]})
	}
	return result
}
