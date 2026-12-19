package battlestatus

import (
	"testing"

	"github.com/gogu-x/gogs/battle/battle/internal/battlestatus/attackdown"
	"github.com/gogu-x/gogs/battle/battle/internal/battlestatus/attackup"
	"github.com/gogu-x/gogs/battle/battle/internal/battlestatus/defensedown"
	"github.com/gogu-x/gogs/battle/battle/internal/battlestatus/defenseup"
	"github.com/gogu-x/gogs/battle/battle/internal/battlestatus/haste"
	"github.com/gogu-x/gogs/battle/battle/internal/battlestatus/slow"
	"github.com/gogu-x/gogs/battle/battle/internal/engine"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
)

// TestAttributeHandlers 验证每个处理器只累计指定属性和方向，保留其他修正。
func TestAttributeHandlers(t *testing.T) {
	type modifier = engine.AttributeModifier
	for _, tc := range []struct {
		name   string
		modify func(*modifier, modifier)
		want   modifier
	}{
		{"增攻", attackup.Handler{}.Modify, modifier{AttackFlat: 13, DefenseFlat: 2, SpeedFlat: 3}},
		{"减攻", attackdown.Handler{}.Modify, modifier{AttackFlat: -5, DefenseFlat: 2, SpeedFlat: 3}},
		{"增防", defenseup.Handler{}.Modify, modifier{AttackFlat: 1, DefenseFlat: 18, SpeedFlat: 3}},
		{"减防", defensedown.Handler{}.Modify, modifier{AttackFlat: 1, DefenseFlat: -6, SpeedFlat: 3}},
		{"加速", haste.Handler{}.Modify, modifier{AttackFlat: 1, DefenseFlat: 2, SpeedFlat: 15}},
		{"减速", slow.Handler{}.Modify, modifier{AttackFlat: 1, DefenseFlat: 2, SpeedFlat: -9}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := modifier{AttackFlat: 1, DefenseFlat: 2, SpeedFlat: 3}
			tc.modify(&got, modifier{AttackFlat: 12, DefenseFlat: 16, SpeedFlat: 12})
			tc.modify(&got, modifier{AttackFlat: -6, DefenseFlat: -8, SpeedFlat: -12})
			if got != tc.want {
				t.Fatalf("属性修正为 %+v，期望 %+v", got, tc.want)
			}
		})
	}
}

// TestCombinedStatuses 验证不同属性及控制状态可以共存，回合到期后只保留限时效果。
func TestCombinedStatuses(t *testing.T) {
	registry := Default()
	var statuses []engine.StatusInstance
	for _, cfg := range []engine.StatusConfig{
		{ID: "5", Kind: pb.StatusType_STATUS_TYPE_ATTRIBUTE_MODIFIER, DurationMS: 3000,
			Modifier: engine.AttributeModifier{AttackFlat: 12, SpeedFlat: 12}},
		{ID: "weaken", Kind: pb.StatusType_STATUS_TYPE_ATTRIBUTE_MODIFIER, DurationTurns: 1,
			Modifier: engine.AttributeModifier{AttackFlat: -6, DefenseFlat: -8, SpeedFlat: -12}},
		{ID: "armor", Kind: pb.StatusType_STATUS_TYPE_ATTRIBUTE_MODIFIER, DurationTurns: 1,
			Modifier: engine.AttributeModifier{DefenseFlat: 16}},
		{ID: "stun", Kind: pb.StatusType_STATUS_TYPE_STUN, DurationTurns: 1},
		{ID: "silence", Kind: pb.StatusType_STATUS_TYPE_SILENCE, DurationMS: 2000},
	} {
		var err error
		statuses, err = registry.Apply(statuses, cfg)
		if err != nil {
			t.Fatal(err)
		}
	}
	if got := registry.Modifier(statuses); got != (engine.AttributeModifier{AttackFlat: 6, DefenseFlat: 8}) {
		t.Fatalf("增减属性合并错误 %+v", got)
	}
	if got := registry.Restrictions(statuses); !got.SkipAction || !got.BlockGuard || !got.BlockActiveSkill {
		t.Fatalf("眩晕和沉默应同时生效 %+v", got)
	}
	statuses = registry.Expire(statuses)
	if got := registry.Modifier(statuses); got != (engine.AttributeModifier{AttackFlat: 12, SpeedFlat: 12}) {
		t.Fatalf("回合结束后应保留增攻和加速 %+v", got)
	}
	if got := registry.Restrictions(statuses); got != (engine.ActionRestrictions{BlockActiveSkill: true}) {
		t.Fatalf("回合结束后应只保留沉默限制 %+v", got)
	}
}
