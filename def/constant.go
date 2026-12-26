package def

import "strconv"

// Actor 名称常量，用于 ActorSystem Spawn/Lookup，避免魔法字符串
const (
	// CROSS 跨服模块
	CROSS = "CROSS"

	PF = "PF"

	Nats = "NATS"

	// Mongo 进程的 MongoDB battle
	Mongo = "Mongo"

	// Guild 联盟 Actor，全局唯一，持有联盟聚合和联盟活动。
	Guild = "Guild"

	// ActorActv 活动 Actor，全局唯一，管理服务器归属活动。
	ActorActv = "ACTV"

	// GameGate 旧 gRPC 网关 Actor，新架构已由 NATS 替代，保留供旧代码引用
	GameGate = "GAMEGATE"

	// BattleService 是独立 Battle 进程内的服务 Actor（manager）。
	BattleService = "BATTLE_SERVICE"

	// BattleClient 是 Game 进程内接收 Battle 生命周期事件的 Actor。
	BattleClient = "BATTLE_CLIENT"

	// ServiceGame 是 etcd 通用服务发现中的 Game 服务类型。
	ServiceGame = "Game"

	// ServiceBattle 是 etcd 通用服务发现中的 Battle 服务类型。
	ServiceBattle = "Battle"

	// ServiceCross 是 etcd 通用服务发现中的 Cross 服务类型。
	ServiceCross = "Cross"

	// CrossClient 是 Game 进程内转发跨服调用并接收跨服推送的 Actor。
	CrossClient = "CROSS_CLIENT"

	// CrossMultiRealm 是独立 Cross 进程内的多人秘境玩法管理 Actor（同时承载单人与组队模式）。
	CrossMultiRealm = "CROSS_MULTIREALM"

	// CrossLadder 是独立 Cross 进程内的天梯赛玩法管理 Actor（支持 1v1 及未来 3v3/5v5 扩展）。
	CrossLadder = "CROSS_LADDER"

	// PlayKeyMultiRealm 是多人秘境玩法在底层房间上的归属标识，防止跨玩法串房加入。
	PlayKeyMultiRealm = "multirealm"

	// PlayKeyLadder 是天梯赛玩法标识（供未来 3v3/5v5 预组队房间复用 cross/room 时隔离）。
	PlayKeyLadder = "ladder"

	// CrossRoomActorPrefix 是运行期底层每个玩法房间实例 Actor 注册名的前缀。
	CrossRoomActorPrefix = "CROSS_ROOM_ACTOR_"

	// BattleActorPrefix 是运行期每个 per-battle battle 注册名的前缀。
	// 完整注册名由 BattleActorName(battleID) 生成，Game 与 Battle 两端用同一
	// 拼法派生，作为 NATS 消息的 TaggerName 直达对应战斗 battle。
	BattleActorPrefix = "BATTLE_ACTOR_"

	Web = "Web"

	// PlatformRegistry 平台多项目 Actor 注册中心。
	PlatformRegistry = "PF_REGISTRY"

	// GMT 游戏服公共 GMT Actor 名称。
	GMT = "GMT"
)

// PlatformProjectActorName 返回单个项目的隔离 Actor 注册名。
func PlatformProjectActorName(projectID string) string { return "PF_PROJECT_" + projectID }

// BattleActorName 返回某场战斗的 per-battle battle 注册名（跨进程 NATS 寻址目标）。
func BattleActorName(battleID string) string { return BattleActorPrefix + battleID }

// CrossRoomActorName 返回单个跨服多人房间实例 Actor 的跨进程 NATS 寻址注册名。
func CrossRoomActorName(roomID string) string { return CrossRoomActorPrefix + roomID }

// SessionAgentPrefix 是玩家网关会话代理注册名的前缀。
const SessionAgentPrefix = "gateway-uid-"

// SessionAgentName 返回玩家网关会话代理的注册名，只含玩家编号。
//
// 同一玩家顶号时新代理以同名注册并覆盖旧登记；旧代理退出时框架只删除 PID 一致的登记，
// 因此按该名称查找总是得到当前会话代理。推送方据此直接投递，不经过游戏网关。
func SessionAgentName(uid uint64) string { return SessionAgentPrefix + strconv.FormatUint(uid, 10) }
