package configtest

import (
	"testing"

	"github.com/gogu-x/gogs/glconf"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
)

// DamageSkill 描述测试用的单体伤害技能，系数按千分比填写，时间单位为毫秒。
type DamageSkill struct {
	ID                int32
	Coefficient       int32
	Flat              int64
	InitialCooldownMS int32
	CooldownMS        int32
	MonsterWindupMS   int32
}

// DamageSkills 返回供 SetBattleConfigsForTest 使用的 1 号普攻和可选主动技能，
// 同时安装指令触发与伤害效果，测试结束后恢复原技能主表与规则表。
func DamageSkills(t *testing.T, active ...DamageSkill) []*glconf.BattleSkillCfg {
	t.Helper()
	oldSkills := glconf.GetAllBattleSkillCfg()
	oldTriggers, oldConditions := glconf.GetAllBattleSkillTriggerCfg(), glconf.GetAllBattleSkillConditionCfg()
	oldEffects := glconf.GetAllBattleSkillEffectCfg()
	t.Cleanup(func() {
		if err := glconf.SetBattleSkillCfgForTest(oldSkills); err != nil {
			t.Error(err)
		}
		if err := glconf.SetBattleSkillRulesForTest(oldTriggers, oldConditions, oldEffects); err != nil {
			t.Error(err)
		}
	})

	// 与 BattleSkillTriggerCfg 的出手时机编号保持一致，测试夹具独立于战斗内部包。
	const (
		basicCommand, activeCommand int32 = 1, 2
		cooldownCast                int32 = 1
		effectDamage                int32 = 1
	)
	var skills []*glconf.BattleSkillCfg
	var triggers []*glconf.BattleSkillTriggerCfg
	var effects []*glconf.BattleSkillEffectCfg
	for i, spec := range append([]DamageSkill{{ID: 1, Coefficient: 1000}}, active...) {
		cfg := &glconf.BattleSkillCfg{
			CfgID: spec.ID, SkillID: spec.ID, TriggerIDs: []int32{spec.ID * 10}, TargetRule: int32(pb.TargetRule_TARGET_RULE_ENEMY_SINGLE),
			InitialCooldownMS: spec.InitialCooldownMS, CooldownMS: spec.CooldownMS, MonsterWindupMS: spec.MonsterWindupMS,
		}
		trigger := &glconf.BattleSkillTriggerCfg{
			CfgID: spec.ID * 10, EffectIDs: []int32{spec.ID*100 + 1}, Relation: 1, Priority: 100, CooldownPolicy: cooldownCast,
		}
		if i == 0 {
			cfg.SkillType, cfg.CastRule, trigger.EventType = glconf.SkillBasic, "basic", basicCommand
		} else {
			cfg.SkillType, cfg.CastRule, trigger.EventType = glconf.SkillActive, "active", activeCommand
		}
		skills = append(skills, cfg)
		triggers = append(triggers, trigger)
		effects = append(effects, &glconf.BattleSkillEffectCfg{
			CfgID: spec.ID*100 + 1, EffectType: effectDamage, TargetRule: cfg.TargetRule,
			Coefficient: spec.Coefficient, Flat: spec.Flat,
		})
	}
	if err := glconf.SetBattleSkillRulesForTest(triggers, nil, effects); err != nil {
		t.Fatal(err)
	}
	return skills
}
