package attackup

import "github.com/gogu-x/gogs/battle/battle/internal/engine"

// Handler 处理增攻状态。
type Handler struct{}

// Modify 将本条状态的增攻数值计入总属性修正。
func (Handler) Modify(total *engine.AttributeModifier, change engine.AttributeModifier) {
	if change.AttackFlat > 0 {
		total.AttackFlat += change.AttackFlat
	}
}
