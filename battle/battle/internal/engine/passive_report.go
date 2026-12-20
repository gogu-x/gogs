package engine

import (
	"slices"

	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
)

// passiveReport 只在一次被动触发期间共享，群攻和多段效果各自保留来源，共用一次提示。
type passiveReport struct {
	id        int32
	last      *pb.BattleEvent
	announced []int32 // 本次核心已提示的强化和充能被动。
}

// record 给每条直接效果标注来源，在首条效果上提示主被动。
func (p *passiveReport) record(report *pb.BattleEvent) {
	if p == nil || p.id <= 0 {
		return
	}
	report.PassiveId = p.id
	if p.last == nil {
		report.TriggeredPassiveIds = append(report.TriggeredPassiveIds, p.id)
	}
	p.last = report
}

// announce 为没有独立战报的强化或充能追加一次提示，缺少战报不影响效果结算。
func (p *passiveReport) announce(id int32) {
	if p == nil || p.last == nil || slices.Contains(p.announced, id) {
		return
	}
	p.announced = append(p.announced, id)
	p.last.TriggeredPassiveIds = append(p.last.TriggeredPassiveIds, id)
}

// effectSource 区分原技能的命中记录和被动的展示信息，强化编号只对应本次目标。
type effectSource struct {
	charge    pb.EffectType // 仅积攒核心伤害携带，区分沿用冰爆战报类型的冰锥。
	hit       *strike
	passive   *passiveReport
	modifiers []int32
}
