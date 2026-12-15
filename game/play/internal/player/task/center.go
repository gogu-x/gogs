package task

import (
	tasklib "github.com/gogu-x/tree/task"
)

// Center 是玩家的任务中心运行期数据：事件入口和各系统已绑定的组件，不存盘，玩家加载后由 Open 重建。
type Center struct {
	hub        *tasklib.Hub                 // 玩家任务事件入口，挂载全部已绑定组件。
	components map[int32]*tasklib.Component // 系统分类到已绑定组件的映射。
}

// NewCenter 创建空的任务中心。
func NewCenter() *Center {
	return &Center{hub: &tasklib.Hub{}, components: make(map[int32]*tasklib.Component)}
}

// GetHub 返回玩家任务事件入口，任务中心未打开时返回 nil。
func (c *Center) GetHub() *tasklib.Hub {
	if c == nil {
		return nil
	}
	return c.hub
}

// GetComponent 返回指定分类已绑定的任务组件，未打开、分类未注册或存档绑定失败时返回 nil。
func (c *Center) GetComponent(category int32) *tasklib.Component {
	if c == nil {
		return nil
	}
	return c.components[category]
}

// AddComponent 记录已绑定的组件并挂到玩家事件入口。
func (c *Center) AddComponent(category int32, component *tasklib.Component) {
	c.components[category] = component
	c.hub.Attach(component)
}
