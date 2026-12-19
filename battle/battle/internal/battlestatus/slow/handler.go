package slow

import "github.com/gogu-x/gogs/battle/battle/internal/engine"

// Handler 处理减速状态。
type Handler struct{}

// Modify 将本条状态的减速数值计入总属性修正。
func (Handler) Modify(total *engine.AttributeModifier, change engine.AttributeModifier) {
	if change.SpeedFlat < 0 {
		total.SpeedFlat += change.SpeedFlat
	}
}
