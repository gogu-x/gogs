package defenseup

import "github.com/gogu-x/gogs/battle/battle/internal/engine"

// Handler 处理增防状态。
type Handler struct{}

// Modify 将本条状态的增防数值计入总属性修正。
func (Handler) Modify(total *engine.AttributeModifier, change engine.AttributeModifier) {
	if change.DefenseFlat > 0 {
		total.DefenseFlat += change.DefenseFlat
	}
}
