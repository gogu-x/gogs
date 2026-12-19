package skilleffect

import (
	"github.com/gogu-x/gogs/battle/battle/internal/engine"
	"github.com/gogu-x/gogs/battle/battle/internal/skilleffect/frost"
	"github.com/gogu-x/gogs/battle/battle/internal/skilleffect/frostlink"
	"github.com/gogu-x/gogs/battle/battle/internal/skilleffect/frostthunder"
	"github.com/gogu-x/gogs/battle/battle/internal/skilleffect/icearmor"
	"github.com/gogu-x/gogs/battle/battle/internal/skilleffect/icicle"
	"github.com/gogu-x/gogs/battle/battle/internal/skilleffect/ninethunder"
	"github.com/gogu-x/gogs/battle/battle/internal/skilleffect/shatter"
	"github.com/gogu-x/gogs/battle/battle/internal/skilleffect/shock"
	"github.com/gogu-x/gogs/battle/battle/internal/skilleffect/thunderhaste"
	"github.com/gogu-x/gogs/battle/battle/internal/skilleffect/thundersilence"
)

// passiveHandlers 按 BattlePassiveCfg 编号绑定处理器，不将技能编号当作协议效果类型。
var passiveHandlers = map[int32]engine.PassiveHandler{
	1003: {Trigger: frost.Handler{}.Trigger},          // 凝霜
	1004: {Modify: shatter.Handler{}.Modify},          // 碎冰
	1005: {Trigger: icicle.Trigger},                   // 冰锥
	1006: {Trigger: icearmor.Handler{}.Trigger},       // 玄冰甲
	1007: {Trigger: thunderhaste.Handler{}.Trigger},   // 疾雷
	1008: {Trigger: shock.Handler{}.Trigger},          // 感电
	1009: {Modify: ninethunder.Handler{}.Modify},      // 九霄劫
	1010: {Trigger: thundersilence.Handler{}.Trigger}, // 雷殛
	1011: {Trigger: frostlink.Handler{}.Trigger},      // 霜雷引
	1012: {Trigger: frostthunder.Trigger},             // 劫霜鸣
}

// Passive 返回指定被动的处理器副本，供角色配置编译时绑定。
func Passive(id int32) (engine.PassiveHandler, bool) {
	handler, ok := passiveHandlers[id]
	return handler, ok
}
