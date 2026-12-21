package itest

import (
	"math"
	"testing"
	"time"

	fight "github.com/gogu-x/gogs/battle/battle"
	"github.com/gogu-x/gogs/def"
	"github.com/gogu-x/gogs/game/battle"
	gameevent "github.com/gogu-x/gogs/game/event"
	playinternal "github.com/gogu-x/gogs/game/play/internal"
	"github.com/gogu-x/gogs/game/play/internal/core"
	"github.com/gogu-x/gogs/game/play/internal/logic"
	"github.com/gogu-x/gogs/game/play/internal/logic/realm"
	"github.com/gogu-x/gogs/game/play/internal/player"
	"github.com/gogu-x/gogs/game/play/internal/player/asset"
	"github.com/gogu-x/gogs/game/play/internal/player/cultivation"
	"github.com/gogu-x/gogs/game/play/internal/player/role"
	"github.com/gogu-x/gogs/glconf"
	"github.com/gogu-x/gogs/internal/configtest"
	"github.com/gogu-x/gogs/ipb"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
	common "github.com/gogu-x/gogs/pb/cspb/pb_common"
	"github.com/gogu-x/tree"
	"github.com/gogu-x/tree/comm"
	"github.com/gogu-x/tree/db/mongorpc"
	"go.mongodb.org/mongo-driver/v2/bson"
	"google.golang.org/protobuf/proto"
)

const realmType = pb.BattleType_BATTLE_TYPE_REALM

// installRealmConfig 安装两个共用布局的入口，故意将第二站位配置在第一站位之前。
func installRealmConfig(t *testing.T) {
	t.Helper()
	installSoulJadeConfig(t)
	roles, skills, equips := glconf.GetAllBattleRoleCfg(), glconf.GetAllBattleSkillCfg(), glconf.GetAllBattleEquipCfg()
	monsters, groups, rules := glconf.GetAllBattleMonsterCfg(), glconf.GetAllBattleMonsterGroupCfg(), glconf.GetAllBattleRuleCfg()
	maps, points, items := glconf.GetAllRealmMapCfg(), glconf.GetAllRealmPointCfg(), glconf.GetAllItemCfg()
	t.Cleanup(func() {
		for _, err := range []error{
			glconf.SetBattleConfigsForTest(roles, skills, equips, monsters, groups, rules),
			glconf.SetRealmMapCfgForTest(maps), glconf.SetRealmPointCfgForTest(points), glconf.SetItemCfgForTest(items),
		} {
			if err != nil {
				t.Error(err)
			}
		}
	})
	if err := glconf.SetBattleConfigsForTest(
		[]*glconf.BattleRoleCfg{{CfgID: 1, MaxHP: 1000, Attack: 1000, Speed: 100, DefaultPosition: 1, BasicSkillID: 1}},
		configtest.DamageSkills(t),
		nil,
		[]*glconf.BattleMonsterCfg{
			{CfgID: 21, MaxHP: 100, Attack: 10, Speed: 100, BasicSkillID: 1},
			{CfgID: 22, MaxHP: 100, Attack: 10, Speed: 100, BasicSkillID: 1},
		},
		[]*glconf.BattleMonsterGroupCfg{
			{CfgID: 7, Members: []*common.TypIDVal{{Typ: "battle_monster", Id: 21, Val: 2}, {Typ: "battle_monster", Id: 22, Val: 1}}},
			{CfgID: 31, Members: []*common.TypIDVal{{Typ: "battle_monster", Id: 21, Val: 1}}},
		},
		[]*glconf.BattleRuleCfg{{BattleType: int32(realmType), ATBThreshold: 1000, CritMultiplierPermille: 1500}},
	); err != nil {
		t.Fatal(err)
	}
	if err := glconf.SetItemCfgForTest([]*glconf.ItemCfg{
		{CfgID: 2001, Type: asset.ItemTypeNormal, Name: "玉髓"},
		{CfgID: 3001, Type: asset.ItemTypeNormal, Name: "聚灵丹"},
		{CfgID: testSoulJadeID, Type: asset.ItemTypeSoulJade, Name: "魂玉"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := glconf.SetRealmMapCfgForTest([]*glconf.RealmMapCfg{
		{CfgID: 1, RealmID: "bamboo", LayoutID: 1, CenterX: 512, CenterY: 510, InitialRadius: 186, RevealRadius: 191, ChestRadius: 132},
		{CfgID: 2, RealmID: "well", LayoutID: 1, CenterX: 512, CenterY: 510, InitialRadius: 186, RevealRadius: 191, ChestRadius: 132},
	}); err != nil {
		t.Fatal(err)
	}
	if err := glconf.SetRealmPointCfgForTest([]*glconf.RealmPointCfg{
		{CfgID: 1, LayoutID: 1, PointID: 1, X: 365, Y: 481, Kind: "monster", MonsterGroupID: 7, RewardID: 2001, Count: 30, Name: "竹妖"},
		{CfgID: 2, LayoutID: 1, PointID: 4, X: 679, Y: 481, Kind: "monster", MonsterGroupID: 31, RewardID: 3001, Count: 2, Name: "狼妖"},
		// 保留一个旧版零奖励点，验证兼容原表。
		{CfgID: 3, LayoutID: 1, PointID: 11, X: 706, Y: 328, Kind: "monster", MonsterGroupID: 7, Name: "竹妖"},
		{CfgID: 4, LayoutID: 1, PointID: 26, X: 731, Y: 238, Kind: "boss", MonsterGroupID: 31, RewardID: testSoulJadeID, Count: 1, Name: "狼王"},
		{CfgID: 5, LayoutID: 1, PointID: 101, X: 306, Y: 535, Kind: "chest", RewardID: 2001, Count: 5, Name: "秘藏"},
		{CfgID: 6, LayoutID: 1, PointID: 104, X: 759, Y: 463, Kind: "chest", RewardID: 2001, Count: 80, Name: "秘藏"},
	}); err != nil {
		t.Fatal(err)
	}
}

// realmWin 构造当前玩家在竹林指定点位的单人胜利结算。
func realmWin(pointID int32) *battle.Settlement {
	return &battle.Settlement{
		BattleID: "realm-battle", BattleType: realmType, Outcome: pb.BattleOutcome_BATTLE_OUTCOME_ATTACKER_WIN,
		RealmOwnerUID: testUID, RealmID: "bamboo", RealmPointID: pointID, Participants: []battle.Participant{{UID: testUID}},
	}
}

// assertRealmPoints 断言下发结果只包含指定的可见点。
func assertRealmPoints(t *testing.T, ack *pb.RealmMapAck, ids ...int32) {
	t.Helper()
	if ack == nil || ack.Code != common.ErrCode_OK || len(ack.Points) != len(ids) {
		t.Fatalf("期望可见点 %v，实际 %v", ids, ack)
	}
	for i, id := range ids {
		if ack.Points[i].Id != id {
			t.Fatalf("期望可见点 %v，实际 %v", ids, ack)
		}
	}
}

// TestRealmFogAndPersistence 验证进度、道具和迷雾跨存档恢复，同布局入口相互独立，重复领取不会多发。
func TestRealmFogAndPersistence(t *testing.T) {
	installRealmConfig(t)
	p := logic.NewPlayerData(testUID)
	p.SetAssetMgr(asset.New(nil))
	p.GetRoleMgr().SetCharacter(&role.Role{ID: "hero", ConfigID: 1, Level: 1, Star: 1})
	p.SetDirty(false)
	start := realm.Map(p, "bamboo")
	assertRealmPoints(t, start, 1, 4)
	if start.CenterX != 512 || start.CenterY != 510 || start.InitialRadius != 186 || start.RevealRadius != 191 ||
		start.TotalMonsters != 4 || start.ClearedMonsters != 0 || start.Points[0].MonsterId != 22 || start.Points[1].MonsterId != 21 {
		t.Fatalf("初始地图未按配置下发 %v", start)
	}
	if pt := start.Points[1]; pt.Chest || pt.RewardId != 3001 || pt.RewardCount != 2 {
		t.Fatalf("怪物奖励预览错误 %v", pt)
	}
	for _, req := range []*pb.StartBattleReq{
		{BattleType: realmType, RealmId: "missing", RealmPointId: 4},
		{BattleType: realmType, RealmId: "bamboo", RealmPointId: 11},
		{BattleType: realmType, RealmId: "bamboo", RealmPointId: 26},
		{BattleType: realmType, RealmId: "bamboo", RealmPointId: 4, AllowJoin: true},
		{BattleType: realmType, RealmId: "bamboo", RealmPointId: 4, JoinBattleId: "other"},
		{BattleType: realmType, RealmId: "bamboo", RealmPointId: 4, InitialMembers: []*pb.InitialBattleMember{{Uid: 88}}},
	} {
		if _, code := realm.BuildRequest(p, req); code == common.ErrCode_OK {
			t.Fatalf("错误接受挑战 %v", req)
		}
	}
	for _, change := range []func(*battle.Settlement){
		func(s *battle.Settlement) { s.Outcome = pb.BattleOutcome_BATTLE_OUTCOME_DEFENDER_WIN },
		func(s *battle.Settlement) { s.RealmOwnerUID++ },
		func(s *battle.Settlement) { s.Participants = nil },
		func(s *battle.Settlement) { s.RealmID = "unknown" },
		func(s *battle.Settlement) { s.RealmPointID = 26 },
		func(s *battle.Settlement) { s.BattleType = pb.BattleType_BATTLE_TYPE_TOWER },
	} {
		s := realmWin(4)
		change(s)
		if realm.Settle(p, s) != nil {
			t.Fatalf("错误接受结算 %v", s)
		}
	}
	if realm.ClaimChest(p, "bamboo", 4).Code == common.ErrCode_OK ||
		realm.ClaimChest(p, "bamboo", 104).Code == common.ErrCode_OK || p.IsDirty() || p.Realms != nil || p.GetAssetMgr().Get(3001) != 0 {
		t.Fatal("查询、战败或非法操作写入了玩家进度或奖励")
	}
	won := realm.Settle(p, realmWin(4))
	assertRealmPoints(t, won, 1, 4, 11, 104)
	if !won.Points[1].Cleared || won.Points[1].X != 679 || !won.Points[3].Chest || won.Points[3].RewardId != 2001 ||
		won.Points[3].RewardCount != 80 || won.ClearedMonsters != 1 || !p.IsDirty() {
		t.Fatalf("结算后显示不正确 %v", won)
	}
	if won.ClaimedPointId != 0 || won.Points[1].RewardId != 3001 || won.Points[1].RewardCount != 2 ||
		realm.Settle(p, realmWin(4)) != nil || p.GetAssetMgr().Get(3001) != 2 {
		t.Fatal("战斗奖励未按点位发放一次")
	}
	for _, id := range []int32{4, 104} {
		if _, code := realm.BuildRequest(p, &pb.StartBattleReq{BattleType: realmType, RealmId: "bamboo", RealmPointId: id}); code == common.ErrCode_OK {
			t.Fatalf("错误允许挑战已击杀点或宝箱 %d", id)
		}
	}
	balances := p.GetAssetMgr()
	p.SetAssetMgr(asset.New(map[uint64]int64{2001: math.MaxInt64}))
	if realm.ClaimChest(p, "bamboo", 104).Code == common.ErrCode_OK {
		t.Fatal("余额溢出不应成功")
	}
	p.SetAssetMgr(balances)
	claimed := realm.ClaimChest(p, "bamboo", 104)
	assertRealmPoints(t, claimed, 1, 4, 11)
	if claimed.ClaimedPointId != 104 || p.GetAssetMgr().Get(2001) != 80 {
		t.Fatalf("开箱奖励错误 %v", claimed)
	}
	snapshot := p.DeepCopy()
	boss := realm.Settle(p, realmWin(11))
	assertRealmPoints(t, boss, 1, 4, 11, 26)
	if !boss.Points[3].Boss || boss.Points[3].Chest || boss.Points[3].RewardId != testSoulJadeID ||
		boss.Points[3].RewardCount != 1 || snapshot.GetRealmProgress("bamboo").Cleared[11] {
		t.Fatal("隐藏首领未解锁或存盘快照共享了进度")
	}
	if realm.ClaimChest(p, "bamboo", 26).Code == common.ErrCode_OK || p.GetSoulJadeMgr().CountByConfigID(testSoulJadeID) != 0 {
		t.Fatal("首领奖励不能直接开箱领取")
	}
	wonBoss := realm.Settle(p, realmWin(26))
	assertRealmPoints(t, wonBoss, 1, 4, 11, 26)
	if !wonBoss.Points[3].Cleared || realm.Settle(p, realmWin(26)) != nil || p.GetSoulJadeMgr().CountByConfigID(testSoulJadeID) != 1 {
		t.Fatal("击败首领应且仅应发放一个魂玉实例")
	}
	data, err := bson.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	var saved player.Player
	if err := bson.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	claimed.ClaimedPointId = 0 // 只有本次开箱回执带领取点号。
	if !proto.Equal(claimed, realm.Map(&saved, "bamboo")) ||
		realm.Settle(&saved, realmWin(4)) != nil || realm.ClaimChest(&saved, "bamboo", 104).Code == common.ErrCode_OK ||
		saved.GetAssetMgr().Get(2001) != 80 || saved.GetAssetMgr().Get(3001) != 2 {
		t.Fatal("重新加载后重复击杀、重复领奖或丢失进度")
	}
	assertRealmPoints(t, realm.Map(&saved, "well"), 1, 4)
	other := realmWin(4)
	other.RealmID = "well"
	if ack := realm.Settle(&saved, other); ack == nil || ack.Code != common.ErrCode_OK || saved.GetAssetMgr().Get(3001) != 4 {
		t.Fatal("共用布局的两个入口应各自发放首次击杀奖励")
	}
}

// TestRealmRejectsBrokenConfig 验证配置缺失、异常或重复时不回退到其他入口或爬塔怪物。
func TestRealmRejectsBrokenConfig(t *testing.T) {
	installRealmConfig(t)
	p := logic.NewPlayerData(testUID)
	for _, rows := range [][]*glconf.RealmPointCfg{
		nil,
		{{CfgID: 1, LayoutID: 1, PointID: 4, X: 512, Y: 512, Kind: "monster", MonsterGroupID: 999}},
		{{CfgID: 1, LayoutID: 1, PointID: 4, X: 512, Y: 512, Kind: "monster", MonsterGroupID: 7, RewardID: 999, Count: 1}},
		{{CfgID: 1, LayoutID: 1, PointID: 4, X: 512, Y: 512, Kind: "monster", MonsterGroupID: 7, RewardID: 2001}},
		{{CfgID: 1, LayoutID: 1, PointID: 4, X: 512, Y: 512, Kind: "monster", MonsterGroupID: 7, Count: 5}},
		{{CfgID: 1, LayoutID: 1, PointID: 4, X: 512, Y: 512, Kind: "boss", MonsterGroupID: 7, RewardID: 2001, Count: -1}},
		{{CfgID: 1, LayoutID: 1, PointID: 4, X: 512, Y: 512, Kind: "monster", MonsterGroupID: 7},
			{CfgID: 2, LayoutID: 1, PointID: 4, X: 550, Y: 550, Kind: "monster", MonsterGroupID: 31}},
		{{CfgID: 1, LayoutID: 1, PointID: 4, X: 512, Y: 512, Kind: "monster", MonsterGroupID: 7},
			{CfgID: 2, LayoutID: 1, PointID: 5, X: 550, Y: 550, Kind: "chest", RewardID: 999, Count: 1}},
	} {
		if err := glconf.SetRealmPointCfgForTest(rows); err != nil {
			t.Fatal(err)
		}
		if ack := realm.Map(p, "bamboo"); ack.Code != common.ErrCode_CONFIG_UNAVAILABLE || len(ack.Points) != 0 {
			t.Fatalf("错误配置应禁用地图 %v", ack)
		}
	}
}

// TestRealmEntranceConditions 验证外图门槛取玩家境界和指定入口的首领进度，锁定入口不能越权读取、挑战或领奖。
func TestRealmEntranceConditions(t *testing.T) {
	installRealmConfig(t)
	entry := func(n int32, id string, minRealm int32, required string) *glconf.RealmMapCfg {
		return &glconf.RealmMapCfg{CfgID: n, RealmID: id, LayoutID: 1, CenterX: 512, CenterY: 510,
			InitialRadius: 186, RevealRadius: 191, ChestRadius: 132, MinRealmID: minRealm, RequireBossRealmID: required}
	}
	if err := glconf.SetRealmMapCfgForTest([]*glconf.RealmMapCfg{
		entry(3, "autumn", 0, "bamboo"), entry(2, "cloud", 5, ""),
		entry(1, "bamboo", 0, ""), entry(4, "well", 5, "bamboo"),
	}); err != nil {
		t.Fatal(err)
	}
	p := logic.NewPlayerData(testUID)
	p.SetAssetMgr(asset.New(nil))
	p.GetRoleMgr().SetCharacter(&role.Role{ID: "hero", ConfigID: 1, Level: 1, Star: 1})
	// 准备旧进度，确保宝箱原本可领。同布局另一入口的首领不能满足竹林前置。
	p.RecordRealmPoint("well", 1, false)
	p.RecordRealmPoint("well", 26, false)
	p.SetDirty(false)
	challenge := &pb.StartBattleReq{BattleType: realmType, RealmId: "well", RealmPointId: 4,
		AttackerRoles: []*pb.Role{{CultivationRealmId: 99, Skills: []*pb.RoleSkill{{SkillConfigId: 1101, Level: 20}}}}}
	assertLocked := func() {
		t.Helper()
		if ack := realm.Map(p, "well"); ack.Code != common.ErrCode_INVALID_BATTLE_REQUEST || len(ack.Points) != 0 {
			t.Fatalf("锁定入口泄露地图 %v", ack)
		}
		if _, code := realm.BuildRequest(p, challenge); code != common.ErrCode_INVALID_BATTLE_REQUEST {
			t.Fatalf("锁定入口允许开战 %v", code)
		}
		if ack := realm.ClaimChest(p, "well", 101); ack.Code != common.ErrCode_INVALID_BATTLE_REQUEST || p.GetAssetMgr().Get(2001) != 0 {
			t.Fatalf("锁定入口允许领取 %v", ack)
		}
	}
	assertLocked()
	overview := realm.Overview(p)
	if len(overview.Entries) != 4 || len(overview.Points) != 0 || !overview.Entries[0].Unlocked ||
		overview.Entries[0].RealmId != "bamboo" || overview.Entries[0].TotalMonsters != 4 || p.IsDirty() {
		t.Fatalf("外图统计或顺序错误 %v", overview)
	}
	for _, locked := range overview.Entries[1:] {
		if locked.Unlocked || locked.ClearedMonsters != 0 || locked.TotalMonsters != 0 {
			t.Fatalf("外图泄露锁定入口详情 %v", locked)
		}
	}
	p.SetCultivationMgr(cultivation.New(5, 0))
	if realm.Map(p, "cloud").Code != common.ErrCode_OK {
		t.Fatal("达到境界应解锁仅需境界的入口")
	}
	for _, id := range []int32{4, 11} {
		if realm.Settle(p, realmWin(id)) == nil {
			t.Fatal("竹林普通点位未正常结算")
		}
	}
	assertLocked()
	if realm.Settle(p, realmWin(26)) == nil {
		t.Fatal("竹林首领未正常结算")
	}
	overview = realm.Overview(p)
	if len(overview.Entries) != 4 || !overview.Entries[2].Unlocked || !overview.Entries[3].Unlocked ||
		overview.Entries[0].ClearedMonsters != 3 || overview.Entries[3].ClearedMonsters != 2 {
		t.Fatalf("前置完成后的入口进度不正确 %v", overview)
	}
	req, code := realm.BuildRequest(p, challenge)
	if code != common.ErrCode_OK || req.AttackerRoles[0].CultivationRealmId != 5 || len(req.AttackerRoles[0].Skills) != 0 {
		t.Fatalf("应使用服务端的境界和技能开战 %v %v", req, code)
	}
	p.GetCultivationMgr().SetRealmID(4)
	assertLocked()
	s := realmWin(4)
	s.RealmID = req.RealmId
	if realm.Settle(p, s) == nil || !p.GetRealmProgress("well").Cleared[4] {
		t.Fatal("境界变化不应吞掉已开战的胜利结算")
	}
	if realm.Map(p, "autumn").Code != common.ErrCode_OK || realm.Map(p, "cloud").Code == common.ErrCode_OK {
		t.Fatal("独立门槛不应相互影响")
	}
	p.GetCultivationMgr().SetRealmID(5)
	if ack := realm.ClaimChest(p, "well", 101); ack.ClaimedPointId != 101 || p.GetAssetMgr().Get(2001) != 5 {
		t.Fatalf("门槛恢复后未能领取已揭开的宝箱 %v", ack)
	}
	if err := glconf.SetRealmMapCfgForTest([]*glconf.RealmMapCfg{entry(1, "well", 0, "missing")}); err != nil {
		t.Fatal(err)
	}
	if realm.Map(p, "well").Code != common.ErrCode_CONFIG_UNAVAILABLE {
		t.Fatal("前置入口配置缺失不应放行")
	}
}

// realmLink 使用本地通道代替跨服开战传输，保留玩家、Game 战斗客户端和战斗 Actor 的真实处理。
type realmLink chan *pb.StartBattleReq

// Pick 选取内存中的战斗节点。
func (link realmLink) Pick() (battle.Node, error) {
	return battle.Node{ServerID: 1, NodeID: 1}, nil
}

// Start 保存发往战斗节点的实际开战请求。
func (link realmLink) Start(_ battle.Node, req *pb.StartBattleReq) error {
	link <- req
	return nil
}

// Confirm 测试不需要跨服确认回执。
func (link realmLink) Confirm(battle.Node, *pb.BattleResultConfirmedNtf) error { return nil }

// TestRealmPlayerBattleAndChest 验证点击指定点、实际战斗、胜利结算、同步地图和领取宝箱走通同一条链路。
func TestRealmPlayerBattleAndChest(t *testing.T) {
	installRealmConfig(t)
	agent := newRecorder(def.SessionAgentName(testUID))
	gate := newRecorder(def.GameGate)
	spawnRecorder(t, agent)
	spawnRecorder(t, gate)
	link := make(realmLink, 1)
	client := tree.SpawnOne(battle.New(link, link, 1, 1))
	t.Cleanup(func() { tree.Stop(client) })
	tree.Send(client, gameevent.NewServerOpened())
	pid := spawnPlayerActor(t, func(actor *core.PlayerActor) {
		playinternal.InitRoutes(actor)
		playinternal.InitEvent(actor)
		actor.GetPlayer().SetAssetMgr(asset.New(nil))
		actor.GetPlayer().GetRoleMgr().SetCharacter(&role.Role{ID: "hero", ConfigID: 1, Level: 1, Star: 1})
		core.RegisterSysMsg(actor, (*towerLayer)(nil), func(ctx *core.Context, _ *towerLayer) {
			ctx.Response(ctx.GetPlayer().GetTowerMgr().GetLayer(), nil)
		})
	})
	tree.Send(pid, &ipb.PlayerSessionOpened{UID: testUID, Generation: 7})
	next := func() interface{} {
		t.Helper()
		return receive[*ipb.PushToMsg](t, agent).Msg
	}
	tree.Send(pid, &pb.GetRealmMapReq{UID: testUID})
	if ack := next().(*pb.RealmMapAck); ack.Code != common.ErrCode_PARAM || len(ack.Entries) != 0 {
		t.Fatalf("空入口请求不得隐式返回外图 %v", ack)
	}
	tree.Send(pid, &pb.GetRealmMapReq{UID: testUID, Overview: true})
	if ack := next().(*pb.RealmMapAck); ack.Code != common.ErrCode_OK || len(ack.Entries) != 2 || len(ack.Points) != 0 {
		t.Fatalf("外图查询不应返回点位 %v", ack)
	}
	tree.Send(pid, &pb.GetRealmMapReq{UID: testUID, RealmId: "bamboo"})
	assertRealmPoints(t, next().(*pb.RealmMapAck), 1, 4)
	tree.Send(pid, &pb.StartBattleReq{UID: testUID, BattleType: pb.BattleType_BATTLE_TYPE_TOWER, RealmId: "bamboo", RealmPointId: 4})
	if ack := next().(*pb.StartBattleAck); ack.Code != common.ErrCode_INVALID_BATTLE_REQUEST {
		t.Fatalf("秘境参数不应回退到爬塔 %v", ack)
	}
	tree.Send(pid, &pb.StartBattleReq{UID: testUID, BattleType: realmType, RealmId: "bamboo", RealmPointId: 4,
		MonsterGroupConfigId: 7, BusinessId: "fake", AttackerRoles: []*pb.Role{{RoleId: "fake"}}})
	if ack := next().(*pb.StartBattleAck); ack.Code != common.ErrCode_OK {
		t.Fatal(ack)
	}
	var req *pb.StartBattleReq
	select {
	case req = <-link:
	case <-time.After(time.Second):
		t.Fatal("未发出开战请求")
	}
	if req.MonsterGroupConfigId != 31 || req.BusinessId == "fake" || len(req.AttackerRoles) != 1 || req.AttackerRoles[0].RoleId != "hero" {
		t.Fatalf("未使用当前点位与服务端阵容 %v", req)
	}
	arena := tree.SpawnOne(fight.New(fight.Params{
		BattleID: "realm-it", Seed: 1, Request: req, UID: testUID, Source: fight.Source{ServerID: 1, NodeID: 1},
		Reports: fight.NewMemoryRepository(), Notifier: fight.NotifyFunc(func(_ fight.Source, msg proto.Message) error {
			tree.Send(client, msg)
			return nil
		}),
	}))
	t.Cleanup(func() { tree.Stop(arena) })
	created := next().(*pb.BattleCreatedNtf)
	if len(created.Units) != 2 || created.Units[1].InstanceId != "monster-21-1" {
		t.Fatalf("战斗实际怪物和点位不符 %v", created)
	}
	tree.Send(arena, &pb.BattleInputReq{UID: testUID, BattleId: created.BattleId, UnitId: "hero", SkillId: "1", Sequence: 1})
	delivery := receive[*ipb.DeliverToPlayer](t, gate)
	if delivery.UID != testUID || delivery.RequireOnline {
		t.Fatalf("结算应允许离线投递 %v", delivery)
	}
	for {
		if finished, ok := next().(*pb.BattleFinishedNtf); ok {
			if finished.Outcome != pb.BattleOutcome_BATTLE_OUTCOME_ATTACKER_WIN {
				t.Fatal(finished)
			}
			break
		}
	}
	tree.Send(pid, delivery.Payload)
	if balances := next().(*common.AssetsNtf).Assets; len(balances) != 1 || balances[0].GetId() != 3001 || balances[0].GetCount() != 2 {
		t.Fatalf("击杀奖励余额同步错误 %v", balances)
	}
	assertRealmPoints(t, next().(*pb.RealmMapAck), 1, 4, 11, 104)
	tree.Send(pid, delivery.Payload)
	if layer, err := tree.Request(pid, &towerLayer{}).AwaitTimeout(time.Second); err != nil || layer != int32(1) {
		t.Fatalf("秘境结算不应推进爬塔 %v %v", layer, err)
	}
	tree.Send(pid, &pb.ClaimRealmChestReq{UID: testUID, RealmId: "bamboo", PointId: 104})
	if balances := next().(*common.AssetsNtf).Assets; len(balances) != 1 || balances[0].GetId() != 2001 || balances[0].GetCount() != 80 {
		t.Fatalf("宝箱余额同步错误 %v", balances)
	}
	if ack := next().(*pb.RealmMapAck); ack.ClaimedPointId != 104 {
		t.Fatalf("宝箱未从地图移除 %v", ack)
	}
}

// TestRealmWinRewardFailure 验证发奖失败回执，不推进击杀、揭雾和任务。
func TestRealmWinRewardFailure(t *testing.T) {
	installRealmConfig(t)
	agent := newRecorder(def.SessionAgentName(testUID))
	spawnRecorder(t, agent)
	settled := make(chan struct{}, 1)
	pid := spawnPlayerActor(t, func(actor *core.PlayerActor) {
		playinternal.InitRoutes(actor)
		actor.GetPlayer().SetAssetMgr(asset.New(map[uint64]int64{2001: math.MaxInt64}))
		actor.OnEvent(core.BattleSettled, func(*core.PlayerActor, *comm.Arg) { settled <- struct{}{} }, 0)
	})
	tree.Send(pid, &ipb.PlayerSessionOpened{UID: testUID, Generation: 1})
	tree.Send(pid, realmWin(1))
	ack := receive[*ipb.PushToMsg](t, agent).Msg.(*pb.RealmMapAck)
	if ack.Code == common.ErrCode_OK || ack.RealmId != "bamboo" || len(ack.Points) != 0 {
		t.Fatalf("余额溢出应返回当前秘境的错误回执 %v", ack)
	}
	tree.Send(pid, &pb.GetRealmMapReq{UID: testUID, RealmId: "bamboo"})
	current := receive[*ipb.PushToMsg](t, agent).Msg.(*pb.RealmMapAck)
	assertRealmPoints(t, current, 1, 4)
	if current.ClearedMonsters != 0 || current.Points[0].Cleared || len(settled) != 0 {
		t.Fatal("发放失败不应记录击杀或触发胜利任务")
	}
}

// TestRealmWinDuringLogoutSave 验证断线存盘期间收到战斗胜利仍能一并写入奖励和进度。
func TestRealmWinDuringLogoutSave(t *testing.T) {
	installRealmConfig(t)
	mongo := newRecorder(def.Mongo)
	spawnRecorder(t, mongo)
	pid := tree.SpawnOne(&core.PlayerActor{UID: testUID, Boot: func(actor *core.PlayerActor) {
		playinternal.InitRoutes(actor)
		playinternal.InitEvent(actor)
	}})
	t.Cleanup(func() { tree.Stop(pid) })
	load := receive[*tree.Envelope](t, mongo)
	p := logic.NewPlayerData(testUID)
	p.RecordRealmPoint("well", 1, false)
	load.Respond(p, nil)
	tree.Send(pid, &ipb.PlayerSessionOpened{UID: testUID, Generation: 1})
	tree.Send(pid, &ipb.PlayerGuildMembership{UID: testUID, GuildID: 9})
	tree.Send(pid, &ipb.SessionClosed{UID: testUID, Generation: 1})
	first := receive[*tree.Envelope](t, mongo)
	tree.Send(pid, realmWin(4))
	flush := tree.Request(pid, &ipb.SavePlayer{UID: testUID, Wait: true})
	first.Respond(nil, nil)
	second := receive[*tree.Envelope](t, mongo)
	update := second.Msg.(*mongorpc.UpdateOne).Update.(bson.M)["$set"]
	data, err := bson.Marshal(update)
	if err != nil {
		t.Fatal(err)
	}
	var saved player.Player
	if err := bson.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	if !saved.GetRealmProgress("well").Cleared[1] || saved.GuildID != 9 || !saved.GetRealmProgress("bamboo").Cleared[4] ||
		saved.GetAssetMgr().Get(3001) != 2 {
		t.Fatalf("断线存档缺失入口进度、击杀点或奖励 %v", update)
	}
	assertRealmPoints(t, realm.Map(&saved, "bamboo"), 1, 4, 11, 104)
	second.Respond(nil, nil)
	if _, err := flush.AwaitTimeout(time.Second); err != nil {
		t.Fatal(err)
	}
}
