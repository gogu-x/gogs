package engine

import (
	"fmt"
	"math"
	"math/bits"
	"sort"

	"github.com/gogu-x/gogs/battle/battle/internal/trigger/chance"
)

// 模式 5 对应的专属、分支与通用被动。冰雷的原始十二项仍由通用引擎编译。
const (
	jadeBreakLine     int32 = 1101 // 破阵
	jadeRend          int32 = 1201 // 裂甲
	jadeClearPath     int32 = 1202 // 开路
	jadePartnerShot   int32 = 1102 // 合刃
	jadePierce        int32 = 1203 // 穿杨
	jadeScatter       int32 = 1204 // 连珠
	jadeHeartGuard    int32 = 1103 // 护心
	jadeRampart       int32 = 1205 // 山垒
	jadeReflectShield int32 = 1206 // 反震
	jadePulse         int32 = 1104 // 振脉
	jadeChargeStrike  int32 = 1207 // 奔袭
	jadePack          int32 = 1208 // 狼群
	jadeDoubleEdge    int32 = 1105 // 双刃
	jadeBloodBlade    int32 = 1209 // 血刃
	jadeSwordShadow   int32 = 1210 // 剑影
	jadeWatch         int32 = 1106 // 守望
	jadeScaleArmor    int32 = 1211 // 龙鳞
	jadeReturnDragon  int32 = 1212 // 回龙
	jadeSpring        int32 = 1108 // 引泉
	jadeLotus         int32 = 1215 // 莲心
	jadePetals        int32 = 1216 // 花雨
	jadeIgnite        int32 = 1110 // 焚天
	jadeSpread        int32 = 1219 // 燎原
	jadeDetonate      int32 = 1220 // 熔心
	jadeRescue        int32 = 1111 // 续脉
	jadeShelter       int32 = 1221 // 护元
	jadeRestore       int32 = 1222 // 回魂
	jadeNectar        int32 = 1112 // 饮霞
	jadeMutual        int32 = 1223 // 相濡
	jadeOverflow      int32 = 1224 // 游鳞
	jadeDeferWound    int32 = 1113 // 镇岳
	jadeAvert         int32 = 1225 // 化劫
	jadeChime         int32 = 1226 // 钟鸣
	jadeSeal          int32 = 1114 // 封灵
	jadeCurse         int32 = 1227 // 禁咒
	jadeAcupoint      int32 = 1228 // 封穴
	jadePoison        int32 = 1115 // 蚀骨
	jadeMarrow        int32 = 1229 // 腐髓
	jadeVenomBurst    int32 = 1230 // 毒爆
	jadeMoon          int32 = 1116 // 月轮
	jadeReturnMoon    int32 = 1231 // 归月
	jadeCrescent      int32 = 1232 // 缺月
	jadeEvade         int32 = 1117 // 掠影
	jadeImmunity      int32 = 1233 // 避尘
	jadeFeather       int32 = 1234 // 拂羽
	jadeHarmony       int32 = 1118 // 和鸣
	jadeClearTone     int32 = 1235 // 清商
	jadeBattleSong    int32 = 1236 // 战歌
	jadeInsight       int32 = 1119 // 天机
	jadeRotation      int32 = 1237 // 斗转
	jadeShift         int32 = 1238 // 移星
	jadeAbyss         int32 = 1120 // 归墟
	jadeDevour        int32 = 1239 // 吞星
	jadeRupture       int32 = 1240 // 破界
	jadeSplit         int32 = 2101 // 分春
	jadeCleanse       int32 = 2102 // 涤尘
	jadeLeverage      int32 = 2103 // 借势
	jadeGift          int32 = 2104 // 留锋
	jadeMelt          int32 = 2105 // 融雪
	jadeDrawThunder   int32 = 2106 // 引雷
	jadeThunderArmor  int32 = 2107 // 雷衣
	jadeSpringThunder int32 = 2108 // 春雷
	jadeExploit       int32 = 2109 // 趁隙
	jadeRegulate      int32 = 2110 // 调息
	jadeExecute       int32 = 2111 // 追命
	jadeEmber         int32 = 2112 // 余烬
	jadeReplyShield   int32 = 2113 // 还锋
	jadeBrotherhood   int32 = 2114 // 同袍
)

// jadeArity 固定各效果读取的参数及顺序，数值和冷却来自 BattlePassiveCfg。
var jadeArity = map[int32]int{
	jadeBreakLine:     3, // 破阵 连续普攻次数,减防,持续毫秒
	jadeRend:          2, // 裂甲 减防,持续毫秒
	jadeClearPath:     1, // 开路 额外目标数
	jadePartnerShot:   3, // 合刃 配合窗口毫秒,追击千分比,单人连续普攻次数
	jadePierce:        1, // 穿杨 追击千分比
	jadeScatter:       2, // 连珠 额外目标数,伤害千分比
	jadeHeartGuard:    3, // 护心 施加者生命千分比,护盾毫秒,受伤生命阈值千分比
	jadeRampart:       2, // 山垒 施加者生命千分比,护盾毫秒
	jadeReflectShield: 2, // 反震 已吸收量千分比,攻击上限千分比
	jadePulse:         4, // 振脉 攻击,速度,持续毫秒,单人出手次数
	jadeChargeStrike:  1, // 奔袭 伤害千分比
	jadePack:          3, // 狼群 队友速度,持续毫秒,单人额外速度
	jadeDoubleEdge:    1, // 双刃 未暴击次数
	jadeBloodBlade:    2, // 血刃 伤害千分比,生命上限千分比
	jadeSwordShadow:   1, // 剑影 追击千分比
	jadeWatch:         2, // 守望 生命千分比,受伤次数
	jadeScaleArmor:    2, // 龙鳞 防御,持续毫秒
	jadeReturnDragon:  2, // 回龙 实际治疗千分比,保留毫秒
	jadeSpring:        2, // 引泉 有效出手次数,治疗攻击千分比
	jadeLotus:         2, // 莲心 生命阈值千分比,治疗攻击千分比
	jadePetals:        3, // 花雨 目标数,每秒攻击千分比,持续秒数
	jadeIgnite:        3, // 焚天 目标数,每秒伤害千分比,持续秒数
	jadeSpread:        1, // 燎原 最大转移目标数
	jadeDetonate:      1, // 熔心 额外伤害千分比
	jadeRescue:        3, // 续脉 生命阈值千分比,治疗攻击千分比,受疗保护毫秒
	jadeShelter:       2, // 护元 持续毫秒,减伤千分比
	jadeRestore:       2, // 回魂 生命阈值千分比,额外生命千分比
	jadeNectar:        1, // 饮霞 治疗攻击千分比
	jadeMutual:        2, // 相濡 异目标治疗千分比,同目标治疗千分比
	jadeOverflow:      3, // 游鳞 溢出治疗千分比,受疗者生命上限千分比,护盾毫秒
	jadeDeferWound:    4, // 镇岳 触发生命千分比,暂缓比例千分比,扣血秒数,暂缓上限生命千分比
	jadeAvert:         2, // 化劫 抵消千分比,生效次数
	jadeChime:         2, // 钟鸣 暂缓量千分比,攻击上限千分比
	jadeSeal:          1, // 封灵 沉默毫秒
	jadeCurse:         1, // 禁咒 成功驱散后的沉默毫秒
	jadeAcupoint:      2, // 封穴 减攻,持续毫秒
	jadePoison:        3, // 蚀骨 层数上限,每层伤害千分比,持续秒数
	jadeMarrow:        1, // 腐髓 减疗千分比
	jadeVenomBurst:    1, // 毒爆 伤害千分比
	jadeMoon:          4, // 月轮 普攻次数,首击千分比,二击千分比,三击千分比
	jadeReturnMoon:    1, // 归月 回击伤害千分比
	jadeCrescent:      2, // 缺月 生命阈值千分比,倍率千分比
	jadeEvade:         2, // 掠影 速度,持续毫秒
	jadeImmunity:      1, // 避尘 免控毫秒
	jadeFeather:       2, // 拂羽 生命千分比,护盾毫秒
	jadeHarmony:       2, // 和鸣 配合窗口毫秒,治疗攻击千分比
	jadeClearTone:     2, // 清商 持续毫秒,受疗增加千分比
	jadeBattleSong:    2, // 战歌 伤害千分比,保留毫秒
	jadeInsight:       2, // 天机 施法次数,缩减毫秒
	jadeRotation:      1, // 斗转 治疗技能缩减毫秒
	jadeShift:         2, // 移星 队友缩减毫秒,单人额外缩减毫秒
	jadeAbyss:         3, // 归墟 标记毫秒,记录伤害千分比,攻击上限千分比
	jadeDevour:        1, // 吞星 转移增伤千分比
	jadeRupture:       3, // 破界 最少命中人数,攻击上限千分比,单人命中次数
	jadeSplit:         1, // 分春 实际治疗千分比
	jadeCleanse:       0, // 涤尘 优先解除眩晕
	jadeLeverage:      2, // 借势 保留毫秒,普攻增伤千分比
	jadeGift:          3, // 留锋 实际治疗千分比,保留毫秒,攻击上限千分比
	jadeMelt:          1, // 融雪 治疗攻击千分比
	jadeDrawThunder:   1, // 引雷 天雷充能
	jadeThunderArmor:  2, // 雷衣 防御,持续毫秒
	jadeSpringThunder: 3, // 春雷 配合窗口毫秒,目标数,治疗攻击千分比
	jadeExploit:       1, // 趁隙 伤害千分比
	jadeRegulate:      2, // 调息 每秒生命千分比,持续秒数
	jadeExecute:       2, // 追命 生命阈值千分比,伤害千分比
	jadeEmber:         2, // 余烬 周期伤害次数,追加伤害千分比
	jadeReplyShield:   2, // 还锋 保留毫秒,伤害千分比
	jadeBrotherhood:   3, // 同袍 生命阈值千分比,施加者生命千分比,护盾毫秒
}

type jadeEffect struct {
	extraChance int32
	p           []int64
	cooldown    int64
	ready       int64
	count       int64
}

// NewJadePassive 在编译时校验配置并复制参数，运行中不访问配置表。
func NewJadePassive(id int32, cooldown int64, params []int32) (PassiveConfig, error) {
	n, ok := jadeArity[id]
	if !ok || len(params) != n || cooldown < 0 {
		return PassiveConfig{}, fmt.Errorf("魂玉效果 %d 参数数量 %d 或冷却 %d 无效", id, len(params), cooldown)
	}
	j := &jadeEffect{cooldown: cooldown, p: make([]int64, n)}
	for i, v := range params {
		if v <= 0 {
			return PassiveConfig{}, fmt.Errorf("魂玉效果 %d 参数 %d 必须为正数", id, i)
		}
		j.p[i] = int64(v)
	}
	return PassiveConfig{ID: id, jade: j}, nil
}

// jadeState 只保存本场内与出手、目标、协作窗口相关的状态。
type jadeState struct {
	effects     map[int32]*jadeEffect
	lastTarget  *unit
	partner     map[*unit]int64
	harmony     []jadeCast
	springUntil int64
	rescueUntil int64
	ticks       map[*unit]int64
}

// initJades 为每个角色独立复制计数与冷却，增援不清空原有队友的记录。
func (u *unit) initJades() {
	for _, cfg := range u.Config.PassiveSynergies {
		if cfg.jade == nil {
			continue
		}
		if u.jades.effects == nil {
			u.jades.effects = make(map[int32]*jadeEffect)
		}
		j := *cfg.jade
		j.extraChance = cfg.ExtraChancePermille
		u.jades.effects[cfg.ID] = &j
	}
}

// extraCount 按本场随机序列判定是否额外增加一份，一级没有额外概率且不消耗随机数。
func (b *Battle) extraCount(permille int32) int64 {
	if permille > 0 && chance.Match(permille, b.rng) {
		return 1
	}
	return 0
}

// jade 返回已携带效果的战中数据，未携带时为 nil。
func (u *unit) jade(id int32) *jadeEffect { return u.jades.effects[id] }

// jadeReady 判断指定效果是否可以启动。
func (b *Battle) jadeReady(u *unit, id int32) bool {
	j := u.jade(id)
	return j != nil && u.alive() && b.elapsedMS >= j.ready
}

// useJade 仅在实际触发时消耗冷却与次数。
func (b *Battle) useJade(u *unit, id int32) *jadeEffect {
	if !b.jadeReady(u, id) {
		return nil
	}
	j := u.jade(id)
	j.ready = skillReadyAt(b.elapsedMS, j.cooldown)
	j.count = 0
	return j
}

// countJade 在冷却期间最多保留一次达标机会。
func (b *Battle) countJade(u *unit, id int32, index int) *jadeEffect {
	j := u.jade(id)
	if j == nil {
		return nil
	}
	j.count = min(j.count+1, j.p[index])
	if j.count < j.p[index] {
		return nil
	}
	return b.useJade(u, id)
}

// jadeScale 按千分比向下取整，防止大额伤害乘法溢出。
func jadeScale(value, permille int64) int64 {
	if value <= 0 || permille <= 0 {
		return 0
	}
	hi, lo := bits.Mul64(uint64(value), uint64(permille))
	if hi >= 500 {
		return math.MaxInt64
	}
	q, _ := bits.Div64(hi, lo, 1000)
	return int64(q)
}

// jadeCompare 比较两个非负分数，避免按百分比取整后阈值和排序失真。
func jadeCompare(x, a, y, c int64) int {
	h, l := bits.Mul64(uint64(x), uint64(c))
	k, m := bits.Mul64(uint64(y), uint64(a))
	if h < k || h == k && l < m {
		return -1
	}
	if h == k && l == m {
		return 0
	}
	return 1
}

// jadeLow 判断生命比例是否不高于给定千分比。
func (u *unit) jadeLow(limit int64) bool { return jadeCompare(u.HP, u.Config.MaxHP, limit, 1000) <= 0 }

// jadeOrder 按存活、阵营、血量和站位取稳定顺序，攻防双方均可使用。
func (b *Battle) jadeOrder(owner *unit, allies, low bool, exclude *unit) []*unit {
	var out []*unit
	for _, u := range b.units {
		if u.alive() && (owner.Config.Team == u.Config.Team) == allies && u != exclude {
			out = append(out, u)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, z := out[i], out[j]
		if low {
			if d := jadeCompare(a.HP, a.Config.MaxHP, z.HP, z.Config.MaxHP); d != 0 {
				return d < 0
			}
		}
		return unitLess(a, z)
	})
	return out
}

// jadeLowest 按血量比例选友方，明确排除已受疗者等不可选目标。
func (b *Battle) jadeLowest(owner, exclude *unit) *unit {
	group := b.jadeOrder(owner, true, true, exclude)
	if len(group) == 0 {
		return nil
	}
	return group[0]
}

// jadeSolo 每次判断当前是否还有其他存活队友。
func (b *Battle) jadeSolo(owner *unit) bool {
	for _, u := range b.units {
		if u != owner && u.alive() && u.Config.Team == owner.Config.Team {
			return false
		}
	}
	return true
}
