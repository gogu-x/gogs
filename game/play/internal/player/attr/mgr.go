package attr

import (
	"math"
	"sort"

	"github.com/gogu-x/gogs/pb/cspb/pb_common"
)

// Kind 表示属性词条的来源模块。
type Kind string

// 属性词条来源模块。
const (
	KindEquipment Kind = "equipment" // 已穿戴装备，ID 为装备实例编号。
	KindSoulJade  Kind = "souljade"  // 已镶嵌魂玉，ID 为魂玉实例编号。
	KindTalent    Kind = "talent"    // 已学天赋节点，ID 为节点编号。
)

// Source 标识一个属性词条来源，例如某件装备或某个天赋节点。
type Source struct {
	Kind Kind   // 来源模块。
	ID   string // 来源在模块内的编号。
}

// Mgr 按来源保存玩家当前生效的属性词条，不存盘，玩家加载时由各模块按当前数据重建。
type Mgr struct {
	sources map[Source]map[int32]int64 // 来源到 BuffCfg.id 到数值。
}

// New 创建空的属性词条管理器。
func New() *Mgr { return &Mgr{sources: make(map[Source]map[int32]int64)} }

// Set 用 buffs 整体替换来源的全部词条，buffs 为空时删除该来源；buffs 会被复制，调用方可继续修改。
func (m *Mgr) Set(source Source, buffs map[int32]int64) {
	if m == nil {
		return
	}
	values := make(map[int32]int64, len(buffs))
	for id, value := range buffs {
		if value != 0 {
			values[id] = value
		}
	}
	if len(values) == 0 {
		delete(m.sources, source)
		return
	}
	m.sources[source] = values
}

// Remove 删除来源的全部词条，来源不存在时不做处理。
func (m *Mgr) Remove(source Source) {
	if m != nil {
		delete(m.sources, source)
	}
}

// RemoveKind 删除某个模块的全部来源，模块按当前数据重建前调用。
func (m *Mgr) RemoveKind(kind Kind) {
	if m == nil {
		return
	}
	for source := range m.sources {
		if source.Kind == kind {
			delete(m.sources, source)
		}
	}
}

// Totals 汇总全部来源的词条，返回按 BuffCfg.id 升序的列表。
func (m *Mgr) Totals() []*pb_common.BuffValue { return m.sum(func(Source) bool { return true }) }

// TotalsOf 汇总指定模块全部来源的词条，返回按 BuffCfg.id 升序的列表。
func (m *Mgr) TotalsOf(kind Kind) []*pb_common.BuffValue {
	return m.sum(func(source Source) bool { return source.Kind == kind })
}

// sum 汇总满足条件的来源的词条，累加溢出时取 int64 上限，由战斗服按范围校验拒绝。
func (m *Mgr) sum(match func(Source) bool) []*pb_common.BuffValue {
	totals := make(map[int32]int64)
	if m == nil {
		return Pack(totals)
	}
	for source, buffs := range m.sources {
		if !match(source) {
			continue
		}
		for id, value := range buffs {
			if value > 0 && totals[id] > math.MaxInt64-value {
				totals[id] = math.MaxInt64
				continue
			}
			totals[id] += value
		}
	}
	return Pack(totals)
}

// Pack 把按 BuffCfg.id 汇总的数值转换为协议列表，按编号升序，跳过数值为 0 的词条。
func Pack(buffs map[int32]int64) []*pb_common.BuffValue {
	ids := make([]int32, 0, len(buffs))
	for id, value := range buffs {
		if value != 0 {
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	result := make([]*pb_common.BuffValue, 0, len(ids))
	for _, id := range ids {
		result = append(result, &pb_common.BuffValue{BuffId: id, Value: buffs[id]})
	}
	return result
}
