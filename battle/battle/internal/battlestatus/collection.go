package battlestatus

import (
	"github.com/gogu-x/gogs/battle/battle/internal/battlestatus/attackdown"
	"github.com/gogu-x/gogs/battle/battle/internal/battlestatus/attackup"
	"github.com/gogu-x/gogs/battle/battle/internal/battlestatus/defensedown"
	"github.com/gogu-x/gogs/battle/battle/internal/battlestatus/defenseup"
	"github.com/gogu-x/gogs/battle/battle/internal/battlestatus/haste"
	"github.com/gogu-x/gogs/battle/battle/internal/battlestatus/silence"
	"github.com/gogu-x/gogs/battle/battle/internal/battlestatus/slow"
	"github.com/gogu-x/gogs/battle/battle/internal/battlestatus/stun"
	"github.com/gogu-x/gogs/battle/battle/internal/engine"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
)

// Has 判断指定类型的状态是否仍然有效。
func (Registry) Has(statuses []engine.StatusInstance, kind pb.StatusType) bool {
	for _, status := range statuses {
		if status.IsActive() && status.Config.Kind == kind {
			return true
		}
	}
	return false
}

// Restrictions 合并生效中的控制状态，允许眩晕与沉默同时存在。
func (r Registry) Restrictions(statuses []engine.StatusInstance) engine.ActionRestrictions {
	var restrictions engine.ActionRestrictions
	if r.Has(statuses, pb.StatusType_STATUS_TYPE_STUN) {
		stun.Handler{}.Restrict(&restrictions)
	}
	if r.Has(statuses, pb.StatusType_STATUS_TYPE_SILENCE) {
		silence.Handler{}.Restrict(&restrictions)
	}
	return restrictions
}

// Modifier 逐条汇总属性，同一状态可以同时增减多项属性。
func (Registry) Modifier(statuses []engine.StatusInstance) engine.AttributeModifier {
	var modifier engine.AttributeModifier
	for _, status := range statuses {
		if !status.IsActive() {
			continue
		}
		change := status.Config.Modifier
		attackup.Handler{}.Modify(&modifier, change)
		attackdown.Handler{}.Modify(&modifier, change)
		defenseup.Handler{}.Modify(&modifier, change)
		defensedown.Handler{}.Modify(&modifier, change)
		haste.Handler{}.Modify(&modifier, change)
		slow.Handler{}.Modify(&modifier, change)
	}
	return modifier
}

// Expire 更新状态剩余回合并移除已失效的状态。
func (Registry) Expire(statuses []engine.StatusInstance) []engine.StatusInstance {
	kept := statuses[:0]
	for _, status := range statuses {
		if status.Config.DurationMS > 0 {
			kept = append(kept, status)
			continue
		}
		status.Remaining--
		if status.Remaining > 0 {
			kept = append(kept, status)
		}
	}
	return kept
}
