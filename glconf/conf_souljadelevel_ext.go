package glconf

import (
	"math"
	"sort"
	"sync/atomic"
)

// SoulJadeHedaoScale 合道词条的洗练数值与上限均使用普通属性的十倍。
const SoulJadeHedaoScale = 10

// SoulJadeAffixScale 返回指定数值词条使用的等级表倍率。
func SoulJadeAffixScale(id int32) int64 {
	if id == SoulJadeHedaoID {
		return SoulJadeHedaoScale
	}
	return 1
}

// IsSoulJadeAttribute 判断是否属于魂玉可以新生成的八种千分比词条。
func IsSoulJadeAttribute(id int32) bool {
	switch id {
	case 202, 302, 402, 502, 602, 702, 802, SoulJadeHedaoID:
		return true
	default:
		return false
	}
}

var soulJadeInit atomic.Pointer[LoadoutInitCfg]

// GetSoulJadeInit 返回通过校验的魂玉初始化配置。
func GetSoulJadeInit() *LoadoutInitCfg { return soulJadeInit.Load() }

// loadSoulJadeInit 校验并缓存魂玉初始化参数。
func loadSoulJadeInit(table *CsvConf) {
	if table.NumRecord() != 1 {
		soulJadeInit.Store(nil)
		return
	}
	row := table.Record(0).(*LoadoutInitCfg)
	if row.GetSoulJadeSlotCount() <= 0 || row.GetEssenceItemID() <= 0 {
		soulJadeInit.Store(nil)
		return
	}
	soulJadeInit.Store(row)
}

// SoulJadeRefineCandidate 表示洗练池中的一个配置候选项。
type SoulJadeRefineCandidate struct {
	ID     int32 // 可洗出的数值词条编号。
	Weight int64 // 抽取权重。
}

// GetID 返回词条编号。
func (candidate SoulJadeRefineCandidate) GetID() int32 { return candidate.ID }

// GetWeight 返回抽取权重。
func (candidate SoulJadeRefineCandidate) GetWeight() int64 { return candidate.Weight }

type soulJadeCatalog struct {
	levels []*SoulJadeLevelCfg
	valid  map[int32]*SoulJadeLevelCfg
	pools  map[int32][]SoulJadeRefineCandidate
}

// getLevels 返回按等级升序排列的配置。
func (catalog *soulJadeCatalog) getLevels() []*SoulJadeLevelCfg { return catalog.levels }

// getValid 返回通过校验的等级索引。
func (catalog *soulJadeCatalog) getValid() map[int32]*SoulJadeLevelCfg { return catalog.valid }

// getPools 返回各等级数值洗练池。
func (catalog *soulJadeCatalog) getPools() map[int32][]SoulJadeRefineCandidate { return catalog.pools }

var soulJadeConfig atomic.Pointer[soulJadeCatalog]

// loadSoulJadeLevels 在等级配置更新时重建洗练目录。
func loadSoulJadeLevels(levels *CsvConf) {
	soulJadeConfig.Store(buildSoulJadeCatalog(levels))
}

// buildSoulJadeCatalog 按等级表配置建立数值洗练池。
func buildSoulJadeCatalog(levels *CsvConf) *soulJadeCatalog {
	rows := make([]*SoulJadeLevelCfg, 0, levels.NumRecord())
	valid := make(map[int32]*SoulJadeLevelCfg)
	pools := make(map[int32][]SoulJadeRefineCandidate)
	for index := range levels.NumRecord() {
		level := levels.Record(index).(*SoulJadeLevelCfg)
		rows = append(rows, level)
		if !validSoulJadeLevel(level) {
			continue
		}
		id := level.GetCfgID()
		valid[id] = level
		pool := make([]SoulJadeRefineCandidate, 0, len(level.GetAllowedAttributes()))
		for _, attribute := range level.GetAllowedAttributes() {
			pool = append(pool, SoulJadeRefineCandidate{ID: attribute, Weight: 1})
		}
		pools[id] = pool
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].GetCfgID() < rows[j].GetCfgID() })
	return &soulJadeCatalog{levels: rows, valid: valid, pools: pools}
}

// validSoulJadeLevel 校验等级费用、取值范围、属性编号与词条数量上限。
func validSoulJadeLevel(row *SoulJadeLevelCfg) bool {
	if row.GetCfgID() <= 0 || row.GetUpgradeCost() < 0 {
		return false
	}
	minimum, maximum := row.GetRefineMinPermille(), row.GetRefineMaxPermille()
	if minimum <= 0 || maximum < minimum {
		return false
	}
	seen := make(map[int32]bool)
	attributes := row.GetAllowedAttributes()
	for _, attribute := range attributes {
		if !IsSoulJadeAttribute(attribute) || !ValidPermilleBuff(attribute) || seen[attribute] ||
			int64(maximum)*SoulJadeAffixScale(attribute) > math.MaxInt32 {
			return false
		}
		seen[attribute] = true
	}
	count := row.GetAffixCount()
	return count > 0 && int(count) <= len(attributes)
}

// GetValidSoulJadeLevel 返回通过校验的魂玉等级行。
func GetValidSoulJadeLevel(id int32) *SoulJadeLevelCfg {
	if catalog := soulJadeConfig.Load(); catalog != nil {
		return catalog.getValid()[id]
	}
	return nil
}

// GetNextSoulJadeLevel 返回编号大于当前等级的第一条配置。
func GetNextSoulJadeLevel(current int32) *SoulJadeLevelCfg {
	if catalog := soulJadeConfig.Load(); catalog != nil {
		levels := catalog.getLevels()
		index := sort.Search(len(levels), func(i int) bool { return levels[i].GetCfgID() > current })
		if index < len(levels) {
			return levels[index]
		}
	}
	return nil
}

// GetSoulJadeRefinePool 返回可用于本次抽取的只读候选池。
func GetSoulJadeRefinePool(id int32) []SoulJadeRefineCandidate {
	if catalog := soulJadeConfig.Load(); catalog != nil {
		return catalog.getPools()[id]
	}
	return nil
}
