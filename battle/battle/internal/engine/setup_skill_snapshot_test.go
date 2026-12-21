package engine

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"github.com/gogu-x/gogs/battle/battle/internal/skill"
	"github.com/gogu-x/gogs/glconf"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
	"google.golang.org/protobuf/encoding/protojson"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

var (
	// updateSnapshots 为 true 时重写快照摘要，只在确认行为变化符合预期后使用。
	updateSnapshots = flag.Bool("update-skill-snapshots", false, "重写被动技能战斗快照摘要")
	// dumpSnapshots 指定目录时写出每个技能逐级的完整战报，用于比对差异，不提交到仓库。
	dumpSnapshots = flag.String("dump-skill-snapshots", "", "写出完整战报的目录")
)

// snapshotFile 记录每个被动技能逐级战报的摘要。
const snapshotFile = "testdata/skill_snapshot.txt"

// snapshotCores 让每个场景都携带冰爆和天雷，使依赖核心联动的被动也能被触发。
var snapshotCores = []int32{1001, 1002}

// snapshotExtras 为没有配置来源、但需要其他被动提供触发条件的技能补充携带项，如还锋依赖护心的护盾。
var snapshotExtras = map[int32][]int32{2113: {1103}}

// TestPassiveSkillSnapshots 对每个可升级的被动技能逐级跑同一套固定输入，与已记录的战报摘要比对。
// 用于效果层重构前后确认战斗行为一致：伤害、治疗、状态、冷却和战报提示都必须相同。
func TestPassiveSkillSnapshots(t *testing.T) {
	installPassiveEffects(t)
	var summary bytes.Buffer
	levels := jadeLevels(t)
	for _, row := range jadeSourceRows(t) {
		bands := levels[row.CfgID]
		if len(bands) <= 1 {
			continue
		}
		for i, band := range bands {
			level := int32(i + 1)
			report := snapshotReport(t, row.CfgID, band)
			if *dumpSnapshots != "" {
				dumpSnapshot(t, row.CfgID, level, report)
			}
			sum := sha256.Sum256(report)
			fmt.Fprintf(&summary, "%d L%d sha=%s events=%d self=%d\n", row.CfgID, level,
				hex.EncodeToString(sum[:8]), bytes.Count(report, []byte("\n{")), selfEvents(report, row.CfgID))
		}
	}
	if *updateSnapshots {
		if err := os.MkdirAll(filepath.Dir(snapshotFile), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(snapshotFile, summary.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(snapshotFile)
	if err != nil {
		t.Fatalf("缺少快照 %s，先用 -update-skill-snapshots 生成: %v", snapshotFile, err)
	}
	if diff := diffLines(want, summary.Bytes()); diff != "" {
		t.Fatalf("被动技能战斗快照不一致，用 -dump-skill-snapshots 写出完整战报后比对：\n%s", diff)
	}
}

// snapshotMode 区分三种场景：组队且保留小怪、组队并集火小怪、单人并集火小怪，分别覆盖多目标、斩杀和单人分支。
type snapshotMode struct {
	solo, focus bool
}

// snapshotReport 依次运行全部场景，拼接为一份战报文本。id 为技能编号，band 为该等级的技能档位编号。
func snapshotReport(t *testing.T, id, band int32) []byte {
	t.Helper()
	var out bytes.Buffer
	for _, mode := range []snapshotMode{{}, {focus: true}, {solo: true, focus: true}} {
		fmt.Fprintf(&out, "## solo=%v focus=%v\n", mode.solo, mode.focus)
		out.Write(snapshotScenario(t, id, band, mode))
	}
	return out.Bytes()
}

// snapshotScenario 按固定节奏让双方出手，覆盖暴击、控制、格挡、治疗队友、减益和小怪死亡等触发来源。
func snapshotScenario(t *testing.T, id, band int32, mode snapshotMode) []byte {
	t.Helper()
	solo := mode.solo
	setup, err := snapshotSetup(id, band, solo)
	if err != nil {
		return []byte("error: " + err.Error() + "\n")
	}
	b, err := NewBattle(setup)
	if err != nil {
		return []byte("error: " + err.Error() + "\n")
	}
	var out bytes.Buffer
	var sequence uint64
	submit := func(at int64, actor, skill, target string) {
		b.AdvanceClock(at)
		team := pb.BattleTeam_BATTLE_TEAM_ATTACKER
		if actor == "enemy" || actor == "minion" {
			team = pb.BattleTeam_BATTLE_TEAM_DEFENDER
		}
		sequence++
		ack := b.ApplyInput(&pb.BattleInputReq{BattleId: b.ID(), UnitId: actor, SkillId: skill, TargetId: target, Sequence: sequence}, team)
		fmt.Fprintf(&out, "> %d %s %s %s %s\n", at, actor, skill, target, ack.GetCode())
	}
	heroes := []string{"hero"}
	if !solo {
		heroes = append(heroes, "ally")
	}
	alive := func(id string) bool {
		for _, u := range b.UnitResults() {
			if u.GetInstanceId() == id {
				return u.GetAlive()
			}
		}
		return false
	}
	// focus 决定友方是否集火小怪：组队时队友从开场集火，主角在中段集火；单人时主角从开场集火。
	focus := func(hero string, step int64) string {
		if !mode.focus || !alive("minion") {
			return ""
		}
		if hero == "ally" || solo && step < 12 || step >= 20 && step < 32 {
			return "minion"
		}
		return ""
	}
	for step := int64(0); step < 48; step++ {
		at := step * 250
		// 防守方的主动技与普攻共用出手间隔，每步只安排一个动作，普攻在两名友方之间轮换。
		enemy, target := "basic", ""
		if !solo && step%2 == 1 {
			target = "ally"
		}
		switch {
		case step%9 == 2:
			enemy = "stun"
		case step%9 == 6:
			enemy = "silence"
		case step%11 == 3:
			enemy = "heavy"
		case step%8 == 7:
			enemy, target = "mend", ""
		}
		submit(at, "enemy", enemy, target)
		submit(at, "minion", "basic", "")
		if step%11 == 4 {
			for _, hero := range heroes {
				submit(at+800, hero, "guard", "")
			}
		}
		for i, hero := range heroes {
			submit(at, hero, "basic", focus(hero, step))
			if step%4 == int64(1+i*2) {
				submit(at, hero, "spell", focus(hero, step))
			}
			if step%5 == int64(2+i) {
				submit(at, hero, "heal", "")
			}
		}
	}
	b.AdvanceClock(15000)
	// 完整战报包含时间线上的重击命中、周期结算和到期事件，统一从结算结果中取出。
	result, err := b.Finalize()
	if err != nil {
		fmt.Fprintf(&out, "finalize error: %v\n", err)
		return out.Bytes()
	}
	writeEvents(t, &out, result.Events)
	for _, unit := range result.Units {
		fmt.Fprintf(&out, "unit %s hp=%d alive=%v\n", unit.GetInstanceId(), unit.GetHp(), unit.GetAlive())
	}
	return out.Bytes()
}

// snapshotSetup 让目标技能使用指定档位，来源技能和两个核心固定为一级，避免来源成长干扰比对。
func snapshotSetup(id, band int32, solo bool) (Setup, error) {
	c := NewCompiler()
	status := func(id int32) *StatusConfig {
		s, err := c.buildStatus(id)
		if err != nil {
			panic(err)
		}
		return &s
	}
	effect := func(kind pb.EffectType, coef, flat int64, s *StatusConfig) EffectConfig {
		e := EffectConfig{Kind: kind, CoefficientPermille: coef, Flat: flat, Status: s}
		if s != nil {
			e.StatusID = s.ID
		}
		return e
	}
	command := func(id string, event EventType, rule pb.TargetRule, cooldown int64, effects ...EffectConfig) SkillConfig {
		return SkillConfig{ID: id, CooldownMS: cooldown, TargetRule: rule, Triggers: commandTriggers(event, effects...)}
	}
	damage := effect(pb.EffectType_EFFECT_TYPE_DAMAGE, 1000, 0, nil)
	applied := pb.EffectType_EFFECT_TYPE_APPLY_STATUS
	basic := command("basic", skill.EventBasicCommand, pb.TargetRule_TARGET_RULE_ENEMY_SINGLE, 0, damage)
	spell := command("spell", skill.EventActiveCommand, pb.TargetRule_TARGET_RULE_ENEMY_SINGLE, 1000,
		damage, effect(applied, 0, 0, status(10)), effect(applied, 0, 0, status(15)))
	heal := command("heal", skill.EventActiveCommand, pb.TargetRule_TARGET_RULE_ALLY_LOWEST_HP, 1250,
		effect(pb.EffectType_EFFECT_TYPE_HEAL, 0, 200, nil))
	hero := UnitConfig{InstanceID: "hero", Team: pb.BattleTeam_BATTLE_TEAM_ATTACKER, MaxHP: 1500, Attack: 120, Defense: 20, Speed: 100,
		GuardEnabled: true, Skills: NewSkillSet(basic, []SkillConfig{spell, heal}, nil)}
	ally := hero
	ally.InstanceID, ally.Position = "ally", 2

	stun := command("stun", skill.EventActiveCommand, pb.TargetRule_TARGET_RULE_ENEMY_SINGLE, 0, effect(applied, 0, 0, status(1)))
	silence := command("silence", skill.EventActiveCommand, pb.TargetRule_TARGET_RULE_ENEMY_SINGLE, 0, effect(applied, 0, 0, status(2)))
	heavy := command("heavy", skill.EventActiveCommand, pb.TargetRule_TARGET_RULE_ENEMY_SINGLE, 0, effect(pb.EffectType_EFFECT_TYPE_DAMAGE, 0, 300, nil))
	heavy.WindupMS = 1500
	mend := command("mend", skill.EventActiveCommand, pb.TargetRule_TARGET_RULE_SELF, 0, effect(pb.EffectType_EFFECT_TYPE_HEAL, 0, 400, nil), effect(applied, 0, 0, status(20)))
	foe := UnitConfig{InstanceID: "enemy", Team: pb.BattleTeam_BATTLE_TEAM_DEFENDER, MaxHP: 200000, Attack: 140, Defense: 20, Speed: 100,
		Skills: NewSkillSet(basic, []SkillConfig{stun, silence, heavy, mend}, nil)}
	minion := foe
	minion.InstanceID, minion.Position, minion.MaxHP, minion.Attack = "minion", 2, 600, 40
	minion.Skills = NewSkillSet(basic, nil, nil)

	units := []*UnitConfig{&hero}
	if !solo {
		units = append(units, &ally)
	}
	sources := snapshotSources(id)
	for _, u := range units {
		role := &pb.Role{RoleId: u.InstanceID, RoleConfigId: 1}
		for _, source := range sources {
			role.Skills = append(role.Skills, &pb.RoleSkill{SkillConfigId: source, Level: 1})
		}
		role.Skills = append(role.Skills, &pb.RoleSkill{SkillConfigId: band, Level: 1})
		skills, err := c.buildTriggeredSkills(role)
		if err != nil {
			return Setup{}, err
		}
		u.Skills = u.Skills.WithTriggered(skills)
	}
	list := []UnitConfig{hero}
	if !solo {
		list = append(list, ally)
	}
	list = append(list, foe, minion)
	rules := Rules{ATBThreshold: 10000, DamageVariancePermille: 50, CritChancePermille: 250, CritMultiplierPermille: 1500}
	return Setup{BattleID: "snapshot", Seed: 42, Rules: rules, Strategies: DefaultStrategies(), Units: list}, nil
}

// snapshotSources 收集目标技能依赖的被动：两个核心，加上触发来源和说明来源的递归闭包，按编号排序。
func snapshotSources(id int32) []int32 {
	seen := map[int32]bool{id: true}
	var out []int32
	var visit func(int32)
	visit = func(skill int32) {
		var refs []int32
		if cfg := glconf.GetBattleSkillCfgNoErr(skill); cfg != nil {
			refs = append(refs, cfg.DisplaySourceIDs...)
		}
		if rules := glconf.GetSkillRules(skill); rules != nil {
			for _, trigger := range rules.Triggers {
				refs = append(refs, trigger.Rule.SourceSkillIDs...)
			}
		}
		for _, ref := range refs {
			cfg := glconf.GetBattleSkillCfgNoErr(ref)
			if seen[ref] || cfg == nil || cfg.SkillType != glconf.SkillPassive {
				continue
			}
			seen[ref] = true
			out = append(out, ref)
			visit(ref)
		}
	}
	visit(id)
	for _, core := range append(slices.Clone(snapshotCores), snapshotExtras[id]...) {
		if !seen[core] {
			seen[core] = true
			out = append(out, core)
		}
	}
	slices.Sort(out)
	return out
}

// writeEvents 以压缩 JSON 逐行记录战报，字段顺序按协议编号固定。
func writeEvents(t *testing.T, out *bytes.Buffer, events []*pb.BattleEvent) {
	t.Helper()
	for _, e := range events {
		raw, err := protojson.Marshal(e)
		if err != nil {
			t.Fatal(err)
		}
		var compact bytes.Buffer
		if err := json.Compact(&compact, raw); err != nil {
			t.Fatal(err)
		}
		out.Write(compact.Bytes())
		out.WriteByte('\n')
	}
}

// selfEvents 统计战报中由目标技能产生或提示的行数，用来确认场景确实触发了该技能。
func selfEvents(report []byte, id int32) int {
	re := regexp.MustCompile(fmt.Sprintf(`"passiveId":%d[,}]|"triggeredPassiveIds":\[[0-9,]*\b%d\b`, id, id))
	return len(re.FindAll(report, -1))
}

// dumpSnapshot 写出一份完整战报，文件名包含技能编号和等级。
func dumpSnapshot(t *testing.T, id, level int32, report []byte) {
	t.Helper()
	if err := os.MkdirAll(*dumpSnapshots, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(*dumpSnapshots, fmt.Sprintf("%d_L%02d.txt", id, level)), report, 0o644); err != nil {
		t.Fatal(err)
	}
}

// diffLines 列出前 20 个不同的摘要行。
func diffLines(want, got []byte) string {
	a, b := strings.Split(string(want), "\n"), strings.Split(string(got), "\n")
	var diff []string
	for i := 0; i < max(len(a), len(b)) && len(diff) < 20; i++ {
		var x, y string
		if i < len(a) {
			x = a[i]
		}
		if i < len(b) {
			y = b[i]
		}
		if x != y {
			diff = append(diff, fmt.Sprintf("  期望 %s\n  实际 %s", x, y))
		}
	}
	return strings.Join(diff, "\n")
}
