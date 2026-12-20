# Battle 服务架构与当前实现

更新于 2026-12-20，依据当前工作区的源码和配置表。线上实际时长取决于运行中的 Battle 版本及其加载的配置。

## 客户端驱动的即时战斗

Game从玩家存档组装阵容。Battle 创建后立即推送初始快照，`BattleCreatedNtf.controls` 列出玩家可控制的单位、普攻和主动技能。玩家可从开战时刻发起普攻。普攻间隔由实际普攻时间和攻速决定。玩家可在普攻间隔内或与普攻同一毫秒释放已就绪的主动技能。施法不会重置普攻进度，攻速增减效果仍按实际属性变化生效。

客户端按自己的节奏提交 `BattleInputReq`。每场含 AI 的即时战斗由一个通用 `RobotActor` 驱动全部防守单位，每个单位独立保存策略、请求序号和出手时间。调度器只为最早决策时间安排一次唤醒，同一时刻按站位和实例编号提交，通过同一个引擎入口提交动作。Battle 使用服务端经过时间校验阵营、行动间隔、冷却、技能及目标，普通动作在当前战斗时间结算，带举刀预告的重击按命中时刻结算。客户端可指定敌方单体目标，省略目标时使用配置的选敌规则。玩家主动技能和装备技能按各自的战斗时间冷却。配置为零冷却的主动技能按施放时的攻速间隔限制自身重复施放。机器人保留普攻、技能共用的出手间隔。辅助技能也可显式调用。限时状态通过独立的状态到期或周期任务推进。

怪物的 `BattleMonsterCfg.AIFirstDelayMS` 决定机器人从开战到首次提交动作的等待毫秒数，零表示立即出手。`BattleMonsterCfg.AISkillSequence` 指定机器人循环出招顺序；可重复填写普攻及已携带的主动技能。机器人按自己的速度和动作回执安排下次出手。动作被拒绝时尝试普攻，成功行动后推进序列。旧配置缺少序列时依次使用已有主动技能，无主动技能时普攻。

### 守关重击、架势与反击

爬塔、秘境和首领战的玩家入场即获得架势。允许增援的战斗中，中途加入的玩家也可使用架势。守关怪物使用技能表中的单体重击（技能编号 3、23、43、63、83）时，Battle 锁定本次目标，广播 `SKILL_USED`。预告开始和命中时刻分别在 `start_ms`、`impact_ms`，间隔 1500 毫秒。所有参战者可看到举刀。命中由战斗时间线唤醒，同一时刻先处理已到期任务，再处理新输入。举刀者或锁定目标死亡会使本次重击失效。单位快照的 `windup` 可用于中途入场时恢复预告。

客户端根据自己控制快照的 `can_guard` 显示架势按钮。手动和自动模式中都可发送 `BattleInputReq`，使用同一单位递增的 `sequence`、`skill_id="guard"`，省略目标。Battle 收到后检查操作权、存活、眩晕和架势自己的冷却，成功则立即进入 800 毫秒格挡窗口，架势冷却 3000 毫秒，并将下一次普通行动推迟到至少一个当前出手间隔后。普通出招尚在冷却时也可进入架势。`GUARD_STARTED` 携带更新后的单位和控制快照。

重击命中时只检查被锁定者；窗口覆盖命中时刻时，本次伤害保留 30%（向下取整，至少 1 点），消耗架势并取得一次反击。下一次有效普攻击中时结算 150% 普攻伤害，主动技能保留反击机会。联机页开自动时优先用普攻打出反击。伤害事件的 `guarded`、`counter` 分别标记格挡与反击；各客户端按同一伤害事件的 `hp_after` 更新血量，按 `updated_unit.instance_id` 更新防守者或反击者。全场单位快照含 `guard_until_ms` 和 `counter_ready`，本人的控制快照另含 `guard_ready_ms`。

### 战中装备、天赋与状态

所有使用即时 BattleActor 的玩法都可以在开战后向 Game 的 BattleClient 发起内部 RPC `sspb.ApplyBattleGrantReq`。调用方填写当前战斗编号、玩家 UID、受控单位实例编号和稳定的 `grant_id`，并在装备、天赋节点或战斗状态三种配置编号中选择一项。玩法负责决定何时掉落、谁有领取资格及是否同时更新存档。Battle 只保存本场效果。

- 直接发放时，成功回执表示已经生效。设置 `require_pickup` 时，成功表示已登记候选，拥有者从控制快照的 `available_grants` 展示掉落，发送 `ClaimBattleGrantReq` 指定领取编号。网络超时后使用同一编号重试。
- `GRANT_APPLIED` 事件给出新增记录、单位血量和最新控制信息。持有该单位的客户端按 `next_ready_ms` 安排下次普攻。加速与减速会按比例调整正在等待的时间，授予的状态按配置的毫秒数到期。
- 装备和天赋在本场角色副本上重新编译，增加生命上限时保留已损失的生命值。已领取记录随单位快照和战报保留，当前有效状态以状态实例为准。

爬塔中，玩家控制的单位造成伤害后，若目标怪物剩余生命不高于 75%，且本场仍在进行，Battle 会给出手单位登记缚灵护腕（装备配置 ID `4`）。同一单位每场最多领取一次，领取后按装备配置增加属性。实现见 [tower_drop.go](battle/internal/tower_drop.go)。

### 配置机器人施法策略

怪物表的 `AICastRules` 是按优先级排列的 `TypIDVal[]`。每项的 `ID` 必须是该怪物携带的技能，`Typ` 指定条件，`Val` 指定阈值。配置编译会拒绝未知条件、越界阈值和未携带的技能。

| Typ | 触发条件 |
| --- | --- |
| `self_hp` | 自身生命比例不高于 Val 千分比 |
| `ally_hp` | 任一存活友方（含自身）的生命比例不高于 Val 千分比 |
| `enemy_hp` | 存活敌人中生命比例最低者达到该阈值；敌方单体技能优先打该敌人，比例相同时按实例 ID 排序 |
| `enemy_count` | 存活敌人数至少为 Val |
| `always` | 技能可用即可触发，Val 填 0 |

有规则时，机器人按顺序选第一个条件满足且冷却、沉默检查通过的技能；全部未命中时普攻。无规则时仍使用原有出招序列。血量条件只控制出手时机，治疗与群攻的目标遵循技能自身目标规则。怪物 4 的示例是友方血量 ≤65% 时尝试技能 4 治疗，否则在敌人血量 ≤40% 时尝试技能 3 集火。条件策略按同批到期单位向 Battle 取一次战况快照；决策由 RobotActor 执行，提交时 Battle 仍校验最新状态。

`BattleInputAck.ready_ms` 和 `BattleControl.next_ready_ms` 对玩家表示下次普攻时刻，对机器人表示下次出招时刻。客户端可以同时等待普攻、主动技能各一条回执，按同一单位递增的 `sequence` 匹配。技能回执不重置普攻倒计时。引擎缓存该单位最近一次输入，以及玩家最近的普攻、主动技回执，命中缓存的重发只返回原回执，其余旧序号会被拒绝。装备表 `BattleEquipCfg.ActiveSkillID` 可引用一条战斗技能，穿戴后随角色进入可用动作列表；相同技能编号去重，共用冷却。

爬塔入口支持单人和多人共享战斗。已启动开发环境时可在 gogs 目录执行 `go run ./client/functest -battle -users 1` 查看单用户自动普攻流程。该工具会注册一个测试账号；加 `-battle-skill <技能编号>` 可优先尝试已携带技能，技能不可用时回退普攻。

### 多人开场与中途加入

Battle 收到创建请求后立即按初始名单开战。玩法服可以通过内部 `Begin` 请求传入同一 Game 节点上已确定的 `initial_members`。对外玩家入口只从登录角色生成本人的权威快照，忽略客户端提供的初始队友名单。

| 请求 | 行为 |
| --- | --- |
| 默认请求 | 当前角色立即开战 |
| 玩法服提供初始成员 | 全部初始成员在首个快照中同时入场 |
| `allow_join=true` | 开战后允许同层玩家增援 |
| `join_battle_id=战斗编号` | 加入进行中的战斗；已参战者可请求当前快照 |

每位成员收到全场单位血量和自己的控制信息。运行中加入时，原成员收到有序的 `UNIT_JOINED`，新成员收到含序号基线、当前战斗时间、活动状态和自己输入序号的快照。客户端应以快照替换本地血量和状态，忽略不超过基线的旧事件。Game 检测共享战斗过程事件缺号时向 Battle 请求新快照。结算按战斗编号和 UID 去重，每名成员独立确认。测试客户端可用 `-battle -users 1 -battle-allow-join` 开战，另一进程用 `-battle -users 1 -battle-join <编号>` 加入。

## 1. 服务定位

Battle 是独立的自动战斗计算进程。Game 从玩家内存数据组装权威参战快照，Battle 将快照和配置编译为引擎输入，立即推送初始快照，按输入和状态到期事件逐次结算，终局保存战报并下发结束消息。客户端按事件时间轴播放，Game 处理玩法进度。

职责分为三层：服务管理器管理战斗 Actor 的创建和登记；每场战斗的 Actor 管理执行、推送、战报与退出；引擎负责数值、目标、技能、状态和时间轴。玩家存档和玩法奖励不属于 Battle 引擎职责。

当前已接通有限次数的结束通知重试和超时 Actor 回收，但持久战报、创建失败回传与业务结算确认仍未形成完整闭环，不能将现状描述为可恢复的可靠结算服务。

## 2. 总体结构

```mermaid
flowchart LR
    C[客户端] --> G[Game 玩家 Actor]
    G --> BC[Game 战斗客户端 Actor]
    E[etcd 服务发现] --> BC
    BC --> N[NATS 消息传输]
    N --> M[Battle 服务管理器]
    M --> A[每场战斗独立 Actor]
    CF[内存配置表] --> CP[配置编译器]
    A --> CP
    CP --> EN[确定性战斗引擎]
    A --> EN
    EN --> A
    A --> R[内存战报仓储]
    A --> N
    N --> BC
    BC --> GD[Game 玩家目录]
    GD --> P[在线或临时玩家 Actor]
    P --> T[玩法结算与存档]
    GD --> C
```

### 2.1 目录与职责

以下路径相对于 `gogs` 仓库根目录。

| 位置 | 职责与关键入口 |
| --- | --- |
| `battle/main.go` | 加载连接配置、日志、服务发现、数据库与配置表，启动 Actor 系统 |
| `battle/service/internal/service.go` | 服务管理器，持有 `active`、共享编译器、仓储和通知器 |
| `battle/service/internal/handle.go` | `OnCreateBattle` 生成战斗编号和随机种子；`OnActorStopped` 清理登记 |
| `battle/battle/external.go` | 对其他包公开 Actor 工厂、配置编译器及策略接口 |
| `battle/battle/internal/battle.go` | 单场即时战斗初始化、初始快照保存、事件推送、结果确认 |
| `battle/battle/internal/timer.go` | 结束通知重试、限时状态唤醒 |
| `battle/battle/internal/mode/` | 将不同玩法请求解析为角色和怪物组场景 |
| `battle/battle/internal/battleconfig/` | 读取配置、编译角色属性、技能、状态和魂玉效果 |
| `battle/battle/internal/engine/` | 纯计算核心、时间轴、随机数、事件与结果校验值 |
| `battle/battle/internal/targeting/` | 目标选择注册表及具体策略 |
| `battle/battle/internal/trigger/` | 事件条件、阵营关系、命中积攒、次数、概率、冷却和共鸣窗口 |
| `battle/battle/internal/skilleffect/` | 效果配置定义、效果计算和应用 |
| `battle/battle/internal/battlestatus/` | 状态集合、行动限制、属性修正、持续伤害和持续治疗 |
| `battle/battle/internal/report.go` | 战报模型与仓储接口 |
| `battle/battle/internal/memory_repository.go` | 当前实际使用的内存战报实现 |
| `game/battle/client.go` | 节点选择、单玩家战斗状态、过程去重、结算转交与确认 |
| `game/battle/playback.go` | 根据逻辑事件时间维护下一场战斗准入窗口 |
| `game/play/internal/logic/combat/snapshot.go` | 从玩家状态组装战斗角色快照和爬塔请求 |
| `game/play/internal/ctl/ctl_battle/handle.go` | 响应客户端并触发玩家结算事件 |
| `game/play/internal/logic/tower/logic.go` | 校验爬塔胜利结算，调用 `player/tower.Mgr.Advance` 推进层数 |
| `game/play/internal/logic/realm/` | 校验秘境入口、目标可见性和胜利归属，生成各入口独立的迷雾探索快照 |
| `natsrpc/` | 进程间发布和 Actor 名称寻址 |

依赖方向为 `service → battle → battleconfig/engine`；引擎通过接口使用可替换策略，不反向依赖服务管理器，也不在模拟期间查询配置数据库。

## 3. 启动、寻址与并发模型

`battle/main.go` 的启动顺序是加载连接参数、初始化日志、通过 `cluster.Init` 初始化 etcd 客户端，再通过 `cluster.StartService` 启动区服时间偏移监听并注册 Battle 节点。随后连接 MongoDB、加载配置表、创建 Mongo Actor、Battle 服务管理器和 NATS Actor，最后启动 Actor 系统。

- 时间偏移来自 `--server-id` 对应的 `/time/{serverID}`，服务退出时关闭监听。etcd 初始化、初始时间偏移读取或配置表加载失败会返回错误。Battle 节点使用 `/services/Battle/{serverID}/{nodeID}`，与 Game 共用租约续租和重试逻辑。首次注册失败时记录日志并在后台重试。
- `BattleAddr()` 是注册到服务发现的地址。当前战斗消息通过 NATS 传输，入口没有另行启动该地址的战斗 HTTP 或 TCP 监听。
- Game 的 `ClusterSelector.Pick` 从发现结果中轮询节点，没有按活跃战斗数进行负载分配。
- 管理器注册名为 `BATTLE_SERVICE`；单场 Actor 名为 `BATTLE_ACTOR_<战斗编号>`；Game 接收端为 `BATTLE_CLIENT`。
- 管理器邮箱容量为 1024，单场战斗为 256，Game 战斗客户端及 NATS Actor 各为 100 万。NATS 同步订阅通道容量和待处理消息数上限均为 100 万条，待处理消息还受 64 MiB 字节上限约束。不同战斗由不同 Actor 执行，单场状态在所属 Actor 消息处理中串行推进。
- `OnInit` 只初始化并投递内部启动消息；单场初始化和动作结算在邮箱循环中执行，避免 `SpawnOne` 等待计算与网络下发，阻塞管理器创建其他战斗。
- 编译器和仓储由管理器共享。编译器每场生成独立的引擎输入；内存仓储用读写锁保护战报映射。
- NATS 是共享传输通道。`Cast` 最多等待 5 秒确认本地编码、发布操作完成，不等待远端业务执行成功；逐条事件推送仍会占用战斗 Actor 的处理时间。

依据：`battle/main.go`、`battle/service/internal/service.go`、`battle/battle/internal/battle.go`、`game/battle/client.go`、`natsrpc/external.go`、`natsrpc/internal/nats.go`、`def/constant.go`。

## 4. 一场战斗的完整链路

```mermaid
sequenceDiagram
    participant P as Game 玩家 Actor
    participant C as Game 战斗客户端
    participant M as Battle 管理器
    participant A as 单场战斗 Actor
    participant R as 内存战报仓储
    participant D as Game 玩家目录
    P->>C: Begin（权威快照）
    C->>M: NATS Cast StartBattleReq
    C-->>P: CreateUnknown 状态
    Note over P,C: 客户端成功响应可能尚无战斗编号
    M->>A: 创建 Actor，传入编号和种子
    A->>A: 编译配置并创建引擎
    A->>A: 保存初始快照
    A-->>C: BattleCreatedNtf（初始快照、可用动作）
    loop 战斗进行中
        Note over C,A: 玩家或机器人提交动作、状态任务到期，或到达全场截止时间
        A->>A: 校验并结算
        A-->>C: BattleActionNtf
    end
    A->>R: 保存完整战报
    A-->>C: BattleFinishedNtf
    C->>D: 玩家结算消息
    C-->>A: BattleResultConfirmedNtf
    D->>P: Settlement
    P->>P: 触发玩法事件、更新数据并标脏
    A->>R: Confirm
    A-->>M: ActorStopped
    A->>A: 停止
```

图中确认与玩家结算之间没有完成等待关系：Game 战斗客户端发出确认时，玩家 Actor 可能尚未处理结算。

### 4.1 Game 组装请求

`combat.BuildTowerRequest` 从当前玩家的角色、装备、魂玉、天赋加成和爬塔层数生成请求，覆盖客户端提供的参战数据。爬塔入口按当前层数选怪物组，业务编号为 `tower-玩家编号-层数`。

秘境入口提交 `BATTLE_TYPE_REALM`、`realm_id` 和 `realm_point_id`。`realm.BuildRequest` 校验玩家在该入口的探索记录，并从可见且未击杀的目标点读取怪物组。Battle 按 `BattleRuleCfg` 编号 6 和指定怪物组编译阵容。秘境首领也使用秘境类型，进度按入口、点号分别保存，不推进爬塔层数。

秘境限单人挑战。Game 保留原始开战快照，同一玩家断线后在原节点再次点击同一点可请求当前战斗快照。Battle 校验原参战者、原节点、入口、点号和怪物组。重同步沿用原角色和战斗编号，不添加成员。活动战斗的快照保存在 Game 进程内，重启后不能据此恢复战斗。

角色面板和开战共用 [combat.BuildRole](../game/play/internal/logic/combat/snapshot.go)。各模块按需读取当前玩家数据，返回本次查询的 [loadout.Bonuses](../game/play/internal/logic/loadout/bonuses.go)。角色提供存档主动技能，列表为空时取角色表的默认技能。装备提供已穿戴实例、属性和主动技能。魂玉按槽位提供属性和被动编号。天赋提供已学习节点的属性。玩家加载时无需重建属性。

`combat` 按词条编号累加属性并升序输出。同编号主动技能优先保留角色技能及其等级。被动按编号去重，同效果类型的积攒被动按来源顺序保留首个。角色快照还包含角色配置与实例编号、等级、星级和突破。Game 战斗客户端再次克隆请求，并写入实际来源服务器与节点。

`BusinessId` 当前没有参与 Battle 管理器去重，也未写入最终结果模型。防止重复开战主要依赖 Game 进程内的玩家状态，Battle 管理器本身不按玩家或业务编号做幂等检查。

### 4.2 即时输入与过程下发

收到创建通知后客户端可发起首击。Game 根据玩家当前战斗编号和所属节点转发输入。Battle Actor 处理到期状态后校验动作，在当前战斗时间结算并推送事件，回执给出下次普攻时间。每场共用的机器人 Actor 独立调度各个防守单位。

### 4.3 战斗时长与平局

每场从服务端开战时刻开始计时。当前 [BattleRuleCfg.tsv](../../glconf/BattleRuleCfg.tsv) 各玩法的 `max_duration_ms` 均为 `180000`（3 分钟）。配置库缺少该字段或值为零时，引擎也采用 3 分钟。已有非零值按实际加载值执行，更改配置表后需同步到 Battle 使用的配置库并重新加载。

一方在截止前全灭时立即结算。仍在进行的战斗到达截止时刻即判平局，恰好排在该毫秒的状态或动作也不再结算。战斗 Actor 在最近的状态任务和全场截止时间之间取较早者安排唤醒，因此即使没有玩家输入或待处理状态也能按时结束；此外每秒一次的停手看门狗只推进战斗时间并输出诊断，不代替任何一方出手。中途增援沿用原场次的截止时间，例如第 120 秒加入默认时长的战斗，还剩 60 秒。

`MaxActions` 已移除。行动编号继续用于关联战斗事件，每个单位从自身入场时刻开始计算一次开场冷却（`BattleSkillCfg.InitialCooldownMS`），成功使用技能时开始普通冷却（`CooldownMS`），均为毫秒。眩晕、沉默和停止出手期间冷却照常推进。服务端在 `BattleControl.skill_ready_ms` 中同步各技能的可用时刻，`entered_ms` 标记单位入场时间。`SKILL_USED` 事件的 `skill_ready_ms` 同步该次使用后的截止时刻。以上时刻均相对本场战斗起点，断线重连按快照恢复。战斗状态按服务端经过时间到期。实现见 [input.go](battle/internal/engine/input.go) 和 [timer.go](battle/internal/timer.go)。

### 4.4 收尾与玩法结算

引擎完成后，Actor 保存包含初始快照、全部事件和最终结果的战报，再下发终局事件和结束通知。这里的“保存”当前只是写内存仓储，不能理解为已写入 MongoDB。

Game 按战斗编号和收件人 UID 去重。首次收到结束通知时，先将 `Settlement` 投递到 `GameGate` 玩家目录。成功后写入 `completed`，向在线客户端推送结束通知，再向 Battle 确认。目录可为离线玩家创建临时 Actor 处理结算。重复的结束通知只补发确认。

玩家入口触发 `BattleSettled` 事件。爬塔监听器校验玩法、胜负和参与者后，将当前层数加一并标记玩家数据脏。Game 只在结果成功入队后才释放开战快照。

秘境结算沿用 Game 开战快照中的玩家、入口和点号。本人首次击败可见目标时，玩家 Actor 读取 [RealmPointCfg](../../glconf/RealmPointCfg.tsv) 当前点的 `reward_id` 和 `count`，先发放物品，再记录击杀、揭雾并触发胜利任务。普通资源通过 `AssetsNtf` 推送余额，装备和魂玉进入对应仓库。按入口和点号保存的击杀记录同时用于防止重复发奖。发奖出错时，Game 返回带错误码的 `RealmMapAck`，保留再次挑战的资格。宝箱仍需单独开启。

战斗终局与玩家结算分别投递。客户端从 `RealmMapPoint` 预览奖励，在 `RealmMapAck` 确认当前入口的目标已击杀后展示所得物品。配置调整和上线顺序见[秘境地图配置](../../glconf/秘境地图配置.md)。

## 5. 配置编译与扩展点

编译过程为 `StartBattleReq → mode.Rule.Resolve → 场景与配置解析 → engine.Setup → engine.NewBattle`。

| 配置或策略 | 当前作用 |
| --- | --- |
| `BattleRuleCfg` | 行动间隔系数、战斗时长上限（毫秒）、伤害浮动与暴击参数 |
| `BattleRoleCfg`、`BattleEquipCfg` | 角色基础属性、站位、默认技能与装备加值 |
| `BattleMonsterGroupCfg`、`BattleMonsterCfg` | 怪物组合、站位、属性及技能 |
| `BattleSkillCfg`、`BattleStatusCfg` | 技能目标、冷却、效果与状态配置 |
| `SoulJadeCfg`、`SoulJadeEffectAffixCfg`、`BattlePassiveCfg` | Game 汇总六槽的天生效果、分支与通用词条，Battle 编译并按持有者独立结算 |
| `RoleStatCalculator` | 可替换的角色属性计算 |
| `RoleSkillProgression` | 可替换的技能成长处理，默认实现直接返回原技能 |
| `Strategies` | 目标选择、技能执行、效果解析与应用、状态处理接口 |

默认计算器按 `(角色基础值 + 固定值合计) × (1000 + 千分比合计) / 1000` 计算四项属性，整数除法向下取整。Game 提供的 `Role.buffs` 已包含装备加成，Battle 只计算一次。等级、星级、突破和精炼信息随快照传递，默认计算器未直接使用这些字段。

爬塔、首领、剧情、测试和秘境战斗要求进攻角色与怪物组，禁止传防守角色。秘境还要求一名进攻角色、有效入口和正数点号，拒绝组队。玩家对战要求双方各一个角色且不带怪物组。

玩法解析放在 `mode`，配置到运行时数据的转换放在 `battleconfig`，选敌放在 `targeting`。触发条件由 `trigger` 判断，即时效果由 `skilleffect` 处理，状态生效规则由 `battlestatus` 处理。奖励和进度由 Game 玩家业务模块负责。

## 6. 引擎与确定性

### 6.1 时间轴

玩家普攻间隔及机器人出手间隔（毫秒）为 `max(1, ceil(ATBThreshold / Speed))`，首击由控制端决定。普攻、辅助技能和常规主动技能在接受输入时结算。守关重击在命中时结算。战斗 Actor 的时间轮负责状态任务、重击命中和全场截止时间，机器人 Actor 的时间轮负责 AI 决策。胜负和超时规则见第 4.3 节。

### 6.2 技能、伤害与积攒效果

默认目标策略包括自身、敌方单体、敌方全体和生命值最低的友方。效果包括伤害、治疗、施加状态、冰爆和雷击。

普通伤害、冰爆、天雷、冰锥、劫霜鸣分别在 `skilleffect/damage`、`iceburst`、`thunder`、`icicle`、`frostthunder` 的 `Handler.Resolve` 中直接计算伤害，`Handler.Apply` 负责扣血并记录战报。冰锥和劫霜鸣触发时直接使用各自的处理器，战报类型分别沿用冰爆和普通伤害。

目前五种效果都先取攻防差与 1 中的较大值，乘技能千分比系数后向下取整，再加固定值。各自调用 `EffectContext.RollDamage` 执行随机浮动、暴击和至少 1 点的保底。实际扣血不超过剩余生命值。持续伤害仍由 `battlestatus/dot` 计算。

[被动编译器](battle/internal/battleconfig/passive.go) 读取 [BattlePassiveCfg.tsv](../../glconf/BattlePassiveCfg.tsv)，把触发条件与效果分开绑定。模式 1 使用 `charge.Rule`，模式 2、3 监听自身核心被动，并在[被动效果注册表](battle/internal/skilleffect/passive.go) 按编号绑定处理器。缺少处理器时拒绝编译。模式 4 使用表中指定的事件和通用效果，可配置伤害、治疗或附加状态。

冰爆和雷击的积攒状态保存在每个运行时角色的 `charges` 中，不按阵营共享。原技能对一个目标实际造成正数伤害才记一次有效命中，原技能所有目标结算后再处理积攒与触发。同一角色的技能同类积攒共享阈值；技能显式配置的同类效果优先于魂玉被动配置。

#### 魂玉与战斗快照

每颗魂玉通过 [SoulJadeCfg](../../glconf/SoulJadeCfg.tsv) 的 `innate_effect_id` 绑定一个天生效果。它随镶嵌生效，不占实例词条位。1 级获得主属性，5 级开启本玉第二格，10 和 15 级各开启一个通用位置。分支二选一，可免费切换。升级只提高属性值，品质不放大被动倍率。

[SoulJadeEffectAffixCfg](../../glconf/SoulJadeEffectAffixCfg.tsv) 的 `pool` 为 1、2 时分别进入单人、协作洗练池，3 是本玉分支，4 兼容已有冰爆和天雷。洗练请求的 `pool` 则按协议区分 0 全部、1 属性、2 单人、3 协作。新客户端先消耗一颗未镶嵌魂玉生成候选，确认使用新词条前仍按原词条开战。断线后可通过魂玉查询恢复候选，保留原词条不退材料。

[Game](../game/play/internal/logic/souljade/effects.go) 按槽位去重被动，属性分别累加。旧分支与本玉第二格冲突时优先采用本玉选择。图鉴的推荐搭配只用于展示。已有实例继续使用原词条，代码不会批量覆盖角色存档。

模式 5 的 68 项机制由 [jade.go](battle/internal/engine/jade.go) 按编号绑定，参数顺序看被动表的 `param_notes`，数值来自 `params`，触发冷却使用 `trigger_cooldown_ms`。新增机制时需要同步处理器和参数校验。队友排除自身，友方包括自身，按存活单位判断。留锋以有效治疗量计，持续治疗不递归触发治疗联动。归墟计入建标普攻的直接伤害，持续伤害不计入记录。

#### 冰雷被动的触发顺序

| 被动 | 条件与时点 | 效果 |
| --- | --- | --- |
| 1001 冰爆、1002 天雷 | 每个有效命中目标积攒 1，达到 3 后按携带顺序结算 | 各自对敌方全体造成 1500‰ 伤害，每个核心一次行动最多触发一次 |
| 1004 碎冰 | 冰爆结算前，逐目标检查减速、眩晕、沉默 | 满足任一条件时增加 800‰ 系数 |
| 1009 九霄劫 | 每第 2 次天雷结算前，同次天雷的所有目标共用一次计数 | 增加 1500‰ 系数 |
| 1003 凝霜、1005 冰锥、1006 玄冰甲 | 冰爆所有目标结算后 | 分别施加减速、追加单体伤害、治疗自身并增防 |
| 1007 疾雷、1008 感电、1010 雷殛 | 天雷所有目标结算后 | 分别强化自身、降低敌方防御、施加单体沉默 |
| 1011 霜雷引 | 任一核心完成后 | 另一核心积攒加 1，按正常顺序检查满值 |
| 1012 劫霜鸣 | 两个核心触发间隔不超过 3000 毫秒 | 消耗本次配对记录，保留累计次数，先伤害再眩晕 |

#### 战报中的被动来源与提示

[BattleEvent](../../protocol/cspb/battle/struct.proto) 的 `passive_id` 标明直接产生这条伤害、治疗或状态的被动，普通技能为 0。冰锥和劫霜鸣可据此与冰爆、普通伤害区分。持续伤害、持续治疗和状态移除沿用最近一次施加或刷新时的被动编号。

客户端按 `triggered_passive_ids` 的顺序播放提示。一次被动的群攻或多段效果只在首条直接效果上提示一次。碎冰和九霄劫在第一个实际获得强化的目标上提示。霜雷引实际增加积攒时，提示附在来源核心的最后一条伤害上，同一行动的两个核心可以各提示一次。周期结算和移除不重复提示。模式 5 的队友响应没有对应结算行时会生成瞬时状态事件。持久状态以 `jade_` 加被动编号标识，重连时按该编号恢复显示。

#### 新增事件被动

伤害和治疗通过 [OnDamage 与 OnHeal](battle/internal/engine/health.go) 注册结算回调。同一击依次触发受伤、暴击（若有）、死亡（若有）。每个回调读取这一击结算时的血量快照，后续连锁效果不会改写快照。持续伤害和持续治疗也使用这两个入口，并保留原技能和状态编号。

编写技能效果时，用 `Target.SetHP` 写入生命值。引擎在单次 `Apply` 成功后按这个效果直接写入的生命净变化触发回调。原技能先确认格挡和反击，再通知被动。`Emit` 只输出战报，单独调用不会触发被动或积攒。机器人死亡移除和爬塔掉落在开战时订阅伤害，批末处理，重投战报不会重复执行。

模式 4 的 `TriggerEvent` 指定[触发条件](battle/internal/trigger/registry.go)，`TriggerRelation` 表示事件主体相对于被动持有者的关系，1 为自身，2 为其他友方，3 为敌方。效果目标由 `TargetRule` 和 `StatusTargetRule` 独立选择。

| TriggerEvent | 条件包 | 事件主体和触发时机 |
| --- | --- | --- |
| 1 | `onattack` | 原攻击者，在所有目标结算后、有有效命中时一次，早于积攒 |
| 2 | `ondamaged` | 实际扣血的单位，包含持续伤害 |
| 3 | `oncritical` | 造成正数暴击伤害的单位 |
| 4 | `onheal` | 实际回血的单位，包含直接、被动和持续治疗，溢出部分不计 |
| 5 | `ondeath` | 生命值从正数降至零的单位，可触发自身死亡效果，选敌仍只选存活单位 |
| 6 | `onstatusapplied` | 初次获得或刷新状态的单位，周期跳动及移除不触发 |
| 7 | `onpassive` | 完成核心被动的单位，`SourcePassiveIDs` 可限定来源，空列表表示全部核心 |

模式 4 按持有者和被动编号累计符合事件、关系及来源的次数。`TriggerEveryN` 为 0 或 1 时每次判断，之后检查 `TriggerCooldownMS` 和 `TriggerChancePermille`。冷却从成功触发时起算，到达边界即可触发。概率 0 表示默认必定触发，1000 表示 100%，两者均不消耗随机数。其他概率按千分比抽取。

例如敌方实际回血时，自身获得其回血量的 30%，配置 `TriggerMode=4`、`TriggerEvent=4`、`TriggerRelation=3`、`TargetRule=4`、`HealBasis=1`、`HealCoefficientPermille=300`。敌方缺 40 点生命、尝试治疗 60 点时，计算基数为 40，自身最多恢复 12 点。治疗基数 0 取自身攻击力，2 取自身最大生命值。增攻等状态通过 `StatusID` 和 `StatusTargetRule` 另行配置。该示例仅用于说明，未新增正式被动。

[引擎派发](battle/internal/engine/passive_events.go) 按入场顺序和被动携带顺序执行，派生事件依次入队。同一条连锁中，同一单位的同一个被动最多成功响应一次。独立事件重新判定。反伤致死后不会再启动下一次核心积攒结算。初始状态在所有初始成员入场后触发，战中增援在成功加入后触发。

### 6.3 限时状态与周期效果

[BattleStatusCfg.tsv](../../glconf/BattleStatusCfg.tsv) 中所有状态使用战斗经过时间。角色停手时，眩晕、沉默和属性变化照常解除，持续伤害和治疗照常结算。配置由 `battleconfig` 编译，`engine/status.go` 安排到期和周期任务。

[battlestatus](battle/internal/battlestatus/) 按效果拆分处理器。引擎根据处理结果执行动作、修改生命值并记录战报。

| 入口 | 处理器 | 生效规则 |
| --- | --- | --- |
| `Restrictions` | `stun` | 玩家不能开启架势或释放主动技能，普攻和机器人出招按原间隔消耗出手机会并跳过结算 |
| `Restrictions` | `silence` | 拒绝主动技能，保留普攻和架势 |
| `Modifier` | `attackup`、`attackdown` | 各自累计攻击力的正、负修正 |
| `Modifier` | `defenseup`、`defensedown` | 各自累计防御力的正、负修正 |
| `Modifier` | `haste`、`slow` | 各自累计速度的正、负修正 |
| `Tick` | `dot`、`hot` | 按配置的 `Potency` 分别计算每次持续伤害和持续治疗 |

一个状态可同时贡献多项属性。例如状态 5 同时增加 12 点攻击和 12 点速度，两项共用一个状态实例，统一刷新和移除。各项先累加再计算最终属性，攻击和防御最低为 0，速度最低为 1。

| 场景 | DurationTurns | DurationMS | IntervalMS |
| --- | --- | --- | --- |
| 眩晕、沉默 | 0 | 2000 | 0 |
| 属性变化 | 0 | 2000 或 3000 | 0 |
| 持续伤害 | 0 | 3000 或 4000 | 1000 |
| 持续治疗 | 0 | 4000 | 1000 |

到期时间等于施加时间加持续毫秒数。在战斗截止前，同一时刻先到期、再周期效果、再命中及动作处理；三秒持续、每秒触发的效果在第一、第二秒结算，第三秒只移除。周期任务使用配置的毫秒间隔。

同目标、同来源、同配置编号的限时状态再次施加时刷新持续时间和周期起点，复用实例编号并增加版本。旧任务因版本不匹配失效。不同来源独立存在。

初始状态在开战时刻产生施加事件。协议增加状态实例编号、到期时刻、版本，以及状态移除事件；客户端需按逻辑时间和实例编号更新图标与特效，刷新不能重复创建图标。周期伤害、治疗记录施加者来源。死亡单位不再触发周期效果，整场结束后不等待剩余状态到期，客户端结束演出时清理状态。

速度变化会影响后续行动间隔。进攻方已有的剩余等待时间由 [syncStatusSpeed](battle/internal/engine/grant.go) 按新旧间隔比例折算并向上取整，防守方保留已排定的出手时间。当前没有驱散技能，内部移除入口已支持提前移除后的旧任务失效。配置仅生成代码，没有导入线上数据库，正式使用新配置需按正常发布流程导入，客户端也需要同步协议并接入事件。

### 6.4 重现与校验的边界

随机数采用明确的 `uint64` SplitMix64，配合稳定时间轴排序，使相同引擎输入、种子和策略能够重现结果。结果校验值是战斗编号、类型、胜负、结束毫秒时间、单位结果和完整事件序列的 JSON 编码 SHA-256，因此不同战斗编号也会影响校验值。

目前 `Report` 保存结果和事件，没有保存完整 `Setup`、随机种子或配置版本。`ModeRedeliver` 是重发已有事件，不是根据原始输入重新计算；该模式已有 Actor 内部分支，但管理器没有公开的战报查询或重投路由。

## 7. 状态、存储与可靠性边界

Game 单玩家状态流转为 `Idle → Creating → CreateUnknown → Running → Finished`。本地发布失败回到 `Idle`；收到创建通知进入 `Running`；结束通知可以补偿创建通知缺失，直接进入 `Finished`。`Creating`、`CreateUnknown`、`Running` 阶段禁止再次创建或执行普通重置；`Finished` 阶段还需要等待服务端演出准入窗口结束。

过程事件以 `Sequence` 做内存去重，并记录最大序号。共享战斗和秘境发现事件缺号时，请求 Battle 重发快照。当前没有客户端逐条送达确认。结束通知的校验值被保存，但 Game 没有重算整场事件校验值。

| 项目 | 当前源码事实 | 对架构能力的影响 |
| --- | --- | --- |
| 战报存储 | 管理器装配 `NewMemoryRepository`；启动的 Mongo Actor 未接入该仓储 | 重启丢失战报，不能据此承诺持久恢复 |
| 结束通知重试 | 时间轮按管理器配置的 1 秒间隔重发，最多投递 3 次，耗尽后回收 Actor | 仅重试结束消息，不补齐过程事件；未确认战报仍留在内存 |
| 结算确认 | Game 将结算投递到玩家目录后确认，入队失败时等待 Battle 重发 | 确认不代表玩法已处理或存档成功，存在结算丢失窗口 |
| 创建失败 | 配置编译或引擎构建失败时，Actor 向发起者和初始成员发送 `BattleAdmissionFailedNtf` 后退出 | Game 收到通知后释放创建状态；失败通知丢失时仍可能停留在 `CreateUnknown` |
| 过程推送失败 | 记录日志后继续模拟，没有逐条重发 | 客户端可能缺少演出事件 |
| 幂等范围 | Game 玩家状态和结束去重均为内存数据；爬塔监听器直接加当前层数 | 没有跨重启的业务幂等凭据；不能视为严格的一次结算 |
| 数据保留 | 内存战报和 Game 的 `completed` 无淘汰逻辑 | 长期运行需要补充容量与保留策略 |
| 关服回收 | 管理器 `OnStop` 为空，未实现战报恢复或未确认结果排空流程 | 不能承诺关服期间完成所有在途战斗 |
| 运维参数 | `battle-config`、重试次数与延迟参数有 CLI 声明，但当前管理器仍固定使用默认编译器、1 秒和 3 次 | 修改这些 CLI 参数不会改变当前装配值 |

仓储接口保留持久化抽象，但当前装配仍是内存写入；消息发布仅等待本地发布结果，不代表对端业务成功。

除即时输入、初始快照、结果重试和准入窗口外，上表其余可靠性缺口仍需后续处理。

## 8. 维护与排查入口

| 现象 | 建议按顺序检查 |
| --- | --- |
| 无法创建 | Game 开服状态、权威角色组装、etcd 节点、NATS 发布、管理器包络校验、Actor 配置编译日志 |
| 卡在创建中 | `GetState` 是否为 `CreateUnknown`、创建通知是否产生、是否有编译失败或 NATS 路由失败 |
| 演出断续 | 客户端是否缓存并按逻辑时间播放、事件序号、NATS 队列和推送耗时、动作窗口 |
| 双方停手 | 按 battleID 看 `[战斗/停手]` 的双方调度快照（ready 与最近回执）、`[战斗/停顿]` 的消息断流、`[战斗/慢处理]` 的单条消息耗时；再看客户端 `[BattleView] 战斗消息静默` 告警 |
| 伤害不符合预期 | 角色与装备配置、成长加成、技能效果、伤害浮动及暴击、状态修正 |
| 结束后未更新层数 | Game 结束去重、玩家目录是否收到消息、参与者和玩法类型、`BattleSettled` 监听器、玩家标脏与存盘 |
| Actor 或内存持续增长 | 结果重试是否结束、发布阻塞、内存战报和完成记录的累计量 |

核心日志标识包括 `[战斗/创建]`、`[战斗/执行]`、`[战斗/过程]`、`[战斗/结算]`、`[战斗/回收]`、`[战斗/停手]`、`[战斗/停顿]`、`[战斗/慢处理]`、`[战斗/恢复]`、`[battle/Client.finished]` 与 `[tower/Settle]`。定位同一场战斗时使用战斗编号关联两端日志。

优先完善顺序建议为：先补创建失败和超时状态恢复，再把业务处理确认与持久幂等衔接起来，随后接入持久战报、恢复重投和清理策略，最后完善多玩法入口与负载调度。这是后续建议，不是当前已有能力。

## 9. 源码验证

执行命令：

```sh
go test ./battle/... ./game/battle/...
```

- `./battle/...` 全部通过，包括引擎确定性、即时动作、攻击间隔和状态到期、成长编译、魂玉和冰雷积攒测试。
- `TestBattleDuration` 覆盖连续出手、中途加入以及越过截止时间后按原定时刻判平。
- `TestBattleStreamsBeforeFinalReport` 验证先发送初始快照、按序推送事件，并在结束通知前保存战报。
- `./game/battle` 全部通过。测试已补充开服前置事件，并验证提前收到结果后不能通过创建或重置绕过演出窗口，以及窗口到期后解除时间限制。
- `TestComputedReportRetriesAndRetires` 验证结束通知次数、重试结果一致性与超时回收；`TestSlowDeliveryDoesNotBlockManager` 验证慢投递期间仍可创建另一场战斗。
- 未启动真实 Game/Battle/NATS/etcd/Mongo 环境做端到端验证，未验证真实客户端演出、故障恢复或玩家存盘成功。

协议源位于相邻仓库 `../protocol/cspb/battle/`，错误码位于 `../protocol/cspb/common/error.proto`；`pb/cspb/pb_battle/` 是生成结果。扩展协议时应修改源文件并走现有生成流程。

### 9.1 改动范围与规范例外

本次保留既有 Actor 内部状态和引擎数据模型的直接字段访问方式，涉及 `battle/battle/internal/battle.go`、`timer.go`、`report.go` 和 `game/battle/client.go`、`playback.go`，属于代码规范第 1、4、7 条关于短变量、Getter 与嵌套访问的局部例外。原因是这些状态由所属 Actor 串行维护，批量生成访问方法会扩大本次执行模式和包重命名的改动范围；未据此改变公开协议或现有接口。配置组装层已有的属性访问方法已按新目录重新生成。

限时状态扩展沿用引擎与配置组装层的直接字段访问，属于同样的局部例外；配置校验及状态策略继续返回既有 `error` 接口，而不改成业务错误码，属于第 10 条的兼容例外。引擎内部状态变更通过确定性战斗事件记录，不逐帧输出日志，属于第 14 条的例外，避免产生大量逐帧日志；Actor 外层保留错误日志。
