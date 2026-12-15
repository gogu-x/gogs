package cultivation

import (
	"github.com/gogu-x/gogs/game/play/internal/player"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_cultivation"
)

// BuildData 组装玩家当前境界、修为和角色等级，丹药数量由公共资源推送。
func BuildData(p *player.Player) *pb.CultivationData {
	m := p.GetCultivationMgr()
	data := &pb.CultivationData{RealmId: m.GetRealmID(), Progress: m.GetProgress()}
	if character, ok := p.GetRoleMgr().GetCharacter(); ok {
		data.RoleLevel = character.GetLevel()
	}
	return data
}
