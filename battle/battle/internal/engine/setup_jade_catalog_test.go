package engine

import (
	"github.com/gogu-x/gogs/glconf"
	"github.com/gogu-x/gogs/internal/configtest"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
	"slices"
	"testing"
)

// jadeSourceRows 按正式技能表顺序筛选被动技能的一级档位，保留同优先级下的携带顺序。
func jadeSourceRows(t *testing.T) []*glconf.BattleSkillCfg {
	t.Helper()
	var result []*glconf.BattleSkillCfg
	for _, row := range configtest.Rows[glconf.BattleSkillCfg](t, "../../../../../glconf") {
		if row.SkillType == glconf.SkillPassive && row.CfgID == row.SkillID {
			result = append(result, row)
		}
	}
	return result
}

// jadeLevels 读取正式魂玉表，按技能编号返回各等级使用的技能档位编号。
func jadeLevels(t *testing.T) map[int32][]int32 {
	t.Helper()
	levels := make(map[int32][]int32)
	for _, row := range configtest.Rows[glconf.SoulJadeCfg](t, "../../../../../glconf") {
		if row.InnateEffectID != 0 {
			levels[row.InnateEffectID] = row.LevelSkillIDs
		}
	}
	return levels
}

// TestJadeSourceCatalog 验证全部魂玉从一级到满级均可编译，所有效果同时携带也能开战。
func TestJadeSourceCatalog(t *testing.T) {
	installPassiveEffects(t)
	c := NewCompiler()
	var ids []int32
	levels := jadeLevels(t)
	for _, row := range jadeSourceRows(t) {
		id := row.CfgID
		ids = append(ids, id)
		bands := levels[id]
		if len(bands) != 20 || bands[0] != id {
			t.Fatalf("%d %s 魂玉等级档位 %v，预期 20 级且一级为技能本身", id, row.Name, bands)
		}
		for i, band := range bands {
			level := i + 1
			compiled, err := c.compileSkill(band)
			if err != nil {
				t.Fatalf("%d %s 等级 %d 编译错误 %v", id, row.Name, level, err)
			}
			if compiled.ConfigID != id || compiled.CastRule != "passive" || len(compiled.Triggers) == 0 {
				t.Fatalf("%d %s 等级 %d 编译后技能归属、等级或触发规则错误", id, row.Name, level)
			}
			for _, trigger := range compiled.Triggers {
				if !trigger.Event.Valid() || len(trigger.Steps) == 0 {
					t.Fatalf("技能 %d 规则 %d 缺少事件或效果", id, trigger.ID)
				}
				for _, step := range trigger.Steps {
					cfg := glconf.GetBattleSkillEffectCfg(step.EffectID)
					if step.ID != id || cfg == nil {
						t.Fatalf("技能 %d 效果 %d 的所属技能或编号错误", id, step.EffectID)
					}
					if LookupAction(EffectType(cfg.EffectType)) != nil && (trigger.Phase.Match == nil || step.Action == nil || step.Config == nil) {
						t.Fatalf("技能 %d 规则 %d 缺少通用效果或参数", id, trigger.ID)
					}
					if LookupPhaseEffect(EffectType(cfg.EffectType)) != nil && (trigger.Phase.Match == nil || step.Handler == nil) {
						t.Fatalf("技能 %d 规则 %d 缺少阶段触发条件或效果处理器", id, trigger.ID)
					}
				}
			}
		}
	}
	if len(ids) != 80 {
		t.Fatalf("魂玉配置应含80种效果，实际 %d", len(ids))
	}
	b := newPassiveEffectBattle(t, ids...)
	for i := uint64(1); i <= 6; i++ {
		b.AdvanceClock(int64(i-1) * 1000)
		ack := b.ApplyInput(&pb.BattleInputReq{BattleId: b.ID(), UnitId: "hero", SkillId: "basic", Sequence: i}, pb.BattleTeam_BATTLE_TEAM_ATTACKER)
		if ack.GetCode() != pb_common.ErrCode_OK {
			t.Fatal(ack)
		}
	}
	b.AdvanceClock(11000)
	if _, err := b.Finalize(); err != nil {
		t.Fatal(err)
	}
}

// TestJadePhaseParameterCount 逐行验证阶段效果参数，避免同一技能的首个错误掩盖后续效果。
func TestJadePhaseParameterCount(t *testing.T) {
	installPassiveEffects(t)
	ids := make(map[int32]bool)
	checked := make(map[int32]bool)
	for _, cfg := range glconf.GetAllBattleSkillCfg() {
		for _, rules := range glconf.GetSkillRules(cfg.CfgID).Triggers {
			timing := EventType(rules.Rule.EventType)
			for _, row := range rules.Effects {
				kind := EffectType(row.EffectType)
				if LookupPhaseEffect(kind) == nil && LookupAction(kind) == nil || checked[row.CfgID] {
					continue
				}
				checked[row.CfgID] = true
				ids[cfg.SkillID] = true
				if _, err := compilePhase(timing, kind, row, SkillStep{}); err != nil {
					t.Fatalf("技能 %d 效果 %d 原始参数错误 %v", cfg.SkillID, row.CfgID, err)
				}
				bad := *row
				bad.Params = append(slices.Clone(row.Params), 99)
				if _, err := compilePhase(timing, kind, &bad, SkillStep{}); err == nil {
					t.Errorf("技能 %d 效果 %d 误接受多余的效果参数", cfg.SkillID, row.CfgID)
				}
			}
		}
	}
	if len(ids) != 68 {
		t.Fatalf("应覆盖 68 个阶段技能，实际 %d", len(ids))
	}
}

// TestIndependentJadeCombos 验证两组主玉各自搭配两颗联动玉时，六个被动均能在同一场战斗中生效。
func TestIndependentJadeCombos(t *testing.T) {
	rows := configtest.Rows[glconf.SoulJadeCfg](t, "../../../../../glconf")
	jades := make(map[int32]int32, len(rows))
	for _, row := range rows {
		jades[row.GetCfgID()] = row.GetInnateEffectID()
	}
	// 冰爆、冰锥、玄冰甲与双刃、血刃、剑影分别覆盖积攒被动和普攻联动。
	setup := jadeTestSetup(t, jades[5007], jades[5023], jades[5024], jades[5005], jades[5039], jades[5040])
	b := startEventBattle(t, setup)
	eventAction(t, b, 0, "enemy", "basic")
	eventAction(t, b, 100, "enemy", "basic")
	eventAction(t, b, 200, "hero", "basic")
	eventAction(t, b, 300, "hero", "basic")
	ice := eventAction(t, b, 400, "hero", "basic")
	if jadeEventAmount(ice, 1001) != 150 || jadeEventAmount(ice, 1005) != 120 || jadeEventAmount(ice, 1006) != 60 ||
		b.Controls()[0].GetDefense() != 32 {
		t.Fatalf("冰爆、冰锥、玄冰甲应同时生效 %v", ice)
	}
	blade := eventAction(t, b, 500, "hero", "basic")
	if jadeEventAmount(blade, 1209) != 52 || jadeEventAmount(blade, 1210) != 75 || b.UnitResults()[0].GetHp() != 912 {
		t.Fatalf("双刃必暴后血刃、剑影应同时生效 %v", blade)
	}
}
