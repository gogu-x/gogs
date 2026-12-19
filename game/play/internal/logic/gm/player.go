package gm

import (
	"encoding/json"

	"github.com/gogu-x/gogs/game/play/internal/player"
)

// playerInfo 返回玩家的 UID、名称和等级。
func playerInfo(p *player.Player, _ string, _ []string) Result {
	data, err := json.Marshal(map[string]any{"uid": p.GetUID(), "name": p.Name, "level": p.Level})
	if err != nil {
		return Result{Code: "internal"}
	}
	return Result{Code: "ok", Output: string(data)}
}
