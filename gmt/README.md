# 独立 GMT

每个项目独立部署一个内嵌前端的 GMT 服务，使用独立的访问地址和凭证。同机部署多个项目时分别设置不同的 gmt.addr 端口。每个项目部署一个 GMT 进程，统一管理该项目的全部区服。Game 不再启动 GMT HTTP 端口。入口为 gmt/main.go。旧版单服资源和任务不会自动导入。

## 代码入口

- gmt/internal/actor.go 和 handle.go 定义唯一的业务 Actor 和消息注册。router.go 负责鉴权与 HTTP 转发。
- gmt/gm 是公共包，只包含指令描述、单行解析、通用参数校验和执行编号。gmt/internal/resolver.go 展开目标并生成预览，handle_command.go 执行查询，handle_task.go 创建与审批任务，scheduler.go 负责调度，dispatcher.go 负责签名和收取回执，repository.go 负责存储。
- Game 侧由 game/cmd 接收指令，双方共用 natsrpc 的请求、异步回调和超时机制。natsrpc/gmt.go 仅负责项目身份和消息签名。协议源文件为 protocol/sspb/gmt.proto。
- GMT 和 Game 需要配套更新。若不同项目使用相同区服号和节点号，请隔离各项目的 NATS 账户或实例，避免通用 Game 主题重叠。

## 启动

在 gogs 目录执行 `make gmt`。该目标按 gmt/web/package-lock.json 安装依赖，执行类型检查和 Vite 构建，再把 gmt/web/dist 嵌入 Go 可执行文件。Windows 使用 `./bin/gmt.exe --env dev` 启动，Linux 使用 `./bin/gmt --env prod`。部署只需程序和对应配置，前端更新后重新打包。单独 go build 不会刷新页面，缺少 dist 时只有后端 API 可用。

GMT 和 Game 均使用 conf.ConnectionFlags 和 conf.LoadAndApply。配置文件默认为 conf/pf.<env>.yaml，可通过 --pf-config 指定。项目编号取自 platform.project_id。命令行的 --platform-project-id 和 --addr 优先于文件中的对应字段。MongoDB 和 NATS 使用公共参数 --mongo-url、--mongo-username、--mongo-password 和 --nats-url，日志目录使用 --log_path。

在对应环境的配置文件中合并以下字段。空凭证仅作示例，不提交真实凭证。可通过环境变量 `GOTREE_<大写环境名>_GMT_RPC_SECRET` 设置签名密钥，优先于 YAML。显式传入 `--pf-config` 时签名密钥只取自指定文件。

本机调试时，Game 和 GMT 都以 `gogs` 为工作目录。当使用默认 dev 配置且上述密钥为空时，两端会读取 `conf/.env` 的 `GOTREE_DEV_GMT_RPC_SECRET`。首次开发可用 `openssl rand -hex 32` 生成随机值，写入该文件并将文件权限设置为 `0600`。此文件由 Git 和 Docker 忽略。更换密钥后重启两端。

```yaml
platform:
  project_id: G1
  http_url: "http://127.0.0.1:7000"
  app_key: ""
  app_secret: ""
gmt:
  addr: "127.0.0.1:7100"
  rpc_secret: ""
  authority: false
```

保留 Game 原有的 `gmt.is_test` 值。GMT 与 Game 的项目、`--env` 和 `gmt.rpc_secret` 必须一致。GMT 只连接 `gmt_<小写项目编号>` 库，无需访问平台库、配置库或游戏库。同一项目的不同环境须隔离 MongoDB、NATS 和密钥。

`gmt.authority` 默认关闭。需要补开区服活动时，在每个区服选定一个 Game 节点单独配置 `gmt.authority: true`。没有负责节点或同区多个有效节点都声明负责时，GMT 拒绝生成补开计划。已提交任务不会自动改投其他节点。

gmt.rpc_secret 至少 32 字节，仅供 GMT 与 Game 通信。操作和审批权限由项目中心分配，同一项目两种权限互斥。Game 的 game/cmd 通过现有 natsrpc 连接订阅命令，GMT 离线不会阻塞 Game 启动。Game 未设置内部密钥时不接收指令和维护通知。不同项目若区服号相同，需隔离游戏库。

登录项目中心后点击对应项目的 GMT。项目中心为各项目配置独立的 GMT 站点地址。页面通过 GET /api/v1/gmt/project 获取项目编号，链接附带的 project 仅用于核对项目。所有管理请求使用同源地址并验证管理凭证。公网部署应通过 HTTPS 访问。GET /healthz 只检查进程响应。

开发热更新可在 gogs/gmt/web 执行 `npm run dev`，打开 `http://localhost:5175/`。开发代理默认连接本机 7100，可在该目录 .env.local 设置 VITE_GMT_API 后重启 Vite。

## 按需查询

平台连接复用 platform.http_url、platform.project_id、platform.app_key 和 platform.app_secret。服务端凭证必须与账号平台对应项目一致。GMT 通过项目握手获取 gmt 范围的服务令牌，浏览器使用项目中心一次性票据兑换的项目会话。

进入玩家管理不会下载账号列表。输入完整账号或指定 UID（最多 50 个）后，GMT 调用账号平台 POST /api/v1/gmt/lookup 获取归属，再通过 NATS 向对应 Game 发送 player.info。节点不可用时仅显示账号归属。提交指令前会再次核对所有目标的 UID 和区服。

## 指令

在「GM 指令」页选择指令和目标，或从玩家管理页带入已选玩家。Game 在签名心跳中上报实际注册的指令。GMT 根据上报内容展示表单、选择执行粒度，并保留用户权限、审批和目标校验。具体命令是否注册、参数是否合法由收到请求的执行端判断。

| 示例 | 目标范围 | 执行方式 |
| --- | --- | --- |
| `player.info` | 玩家 | 每名玩家查询一次 UID、名称和等级 |
| `item.get 2001` | 玩家 | 查询每名玩家的玉髓余额。换成装备或魂玉编号可查持有总数，包含已穿戴或已镶嵌的实例 |
| `asset.adjust 2001 -5 25` | 玩家 | 每名玩家独立校验余额为 25 后扣除普通资源 5 个。预期余额可省略，正数表示增加 |
| `item.add 5001 1` | 玩家 | 给每名选中的玩家发放 1 枚魂玉「烈阳·破阵」，按配置生成独立实例和初始词条 |
| `item.add 4001 1` | 玩家 | 给每名选中的玩家发放 1 件装备「青锋剑」 |
| `item.add 2001 100` | 玩家 | 给每名选中的玩家增加 100 个玉髓 |
| `server.online` | 区服、全服 | 逐节点实时读取网关会话数，按区服和整体汇总。缺失回执单列，全部缺失时无合计值 |
| `server.info` | 区服、全服 | GMT 按区服返回开放状态、测试标记和有效节点数 |
| `project.info` | 全服 | GMT 在当前项目和环境执行一次统计 |
| `config.reload ItemCfg` | 区服、全服 | 逐个 Game 节点从本机配置的 MongoDB 重载指定表 |
| `actv.open 17` | 区服、全服 | 每区由指定节点补开配置允许且正在生效的区服轮次，按配置和轮次复用实例 |

重载仅允许 `ItemCfg`、`EquipmentSlotCfg`、`BattleEquipCfg`、`BattleStatusCfg`、`ActvOnlineCfg`。指令只刷新 Game 进程中的表和已有加载回调，配置发布、战斗进程更新及已有活动实例变更需另行安排。

### 给指定玩家发放道具

在「GM 指令」选择「发放玩家道具」，查找并勾选目标玩家。填入道具编号和数量，或切换到文本输入 `item.add 5001 1`。填写操作原因，预览核对区服、UID 和数量后提交。需要审批时由另一名审批员通过，发放结果在任务明细中查看。

Game 按 `ItemCfg.type` 判断发放方式，数量必须为正整数。每名玩家每次最多增加 1 亿普通资源或 1 万件装备、魂玉。普通资源在线推送余额，装备和魂玉默认未穿戴、未镶嵌，客户端下次查询对应列表时显示。同一执行编号重复投递只生效一次，重新创建任务会再次发放。

### 新增指令

- 玩家指令在 `game/play/internal/logic/gm/execute.go` 的 `routes` 中绑定描述和处理函数。区服及节点指令在 `game/cmd/server.go` 的 `serverRoutes` 中绑定。Game 启动时从这些注册项生成展示目录。新增游戏指令无需在 GMT 或公共包内再登记。
- 由 GMT 自行执行的查询在 `gmt/internal/catalog.go` 的 `localQueries` 注册，目前只有 `project.info` 和 `server.info`。各端使用指令名作为权限名。只读 RPC 带有签名保护的只读标记，Game 根据本地注册属性阻止写入。
- 文本模式可以输入展示目录外的单行命令。GMT 按写操作预览和审批，玩家指令按玩家投递，区服和全服指令按节点投递。目标端没有注册时，明细返回 `unsupported_command`。同名指令的范围、读写属性或执行粒度在不同节点之间冲突时，需要先统一节点版本。已审批任务沿用提交时的粒度和目标。

### 请求与审批

接口前缀为 `/api/v1/gmt`。通过 `GET /commands` 读取当前身份可操作的指令、参数和环境。若项目中心在用户信息中返回 `permissions` 数组，GMT 按指令权限名校验执行、审批及任务和指令日志可见范围。未返回该字段时沿用原操作员、审批员角色。

- `player` 提交 `rows`，每项包含 `uid` 和 `sid`，最多 500 人。GMT 每批向账号平台核实最多 50 个 UID。
- `server` 提交非空 `servers` 数组，支持一个或多个区服。
- `global` 覆盖本项目当前环境登记的全部区服，包含维护中的区服。无需传玩家、区服或节点列表。

只读请求走 `POST /query`，直接返回明细并记录审计。写操作先向 `POST /preview` 提交例如下列请求。

```json
{"scope":"server","servers":[1,2],"command":"config.reload ItemCfg","reason":"更新道具配置"}
```

核对预览后，将响应中的 `preview` 添加到原请求并发给 `POST /tasks`。预览有效期 5 分钟，绑定项目、环境、操作员、参数、原因、目标和审批条件。确认时重新校验，重复确认同一份有效预览只创建一个任务。提交后冻结目标，新增区服和节点不会加入该任务。旧客户端省略 `scope` 的玩家请求仍可按旧格式创建任务，缺少预览凭证的旧请求无法按预览去重。

全服写操作必须审批。其他写操作仅在所有目标的区服目录和有效节点均标记为测试服时免审。审批员可查询，用 `POST /tasks/{id}/approve` 或 `POST /tasks/{id}/reject` 审批他人提交的任务。审批员不能提交写操作，提交人不能自审。

### 调度与恢复

- 每项目每环境运行一个 GMT 实例。新任务头保存在 `tasks`，每个执行目标独立保存在 `executions`，操作记录保存在 `audit`。历史内嵌玩家明细和已审核的余额条件继续生效。快照包含区服、可见任务和近期审计，任务量很大时需评估启动和全量返回开销。
- Game 每 3 秒上报一次心跳，超过 12 秒视为失联。多节点区服需全部有效节点回应并确认唯一归属才可投递玩家指令。已知节点失联时暂停该区服的玩家投递，逐节点写操作也无法预览。实时在线人数只累加有效回执，区服列表中的人数来自心跳。
- 每 4 秒调度一次，同一节点最多一个写任务在途。新任务从提交起 24 小时内有效，过期后停止下发未执行的目标。项目、环境和目录版本必须匹配。玩家变更和成功回执一起存盘，节点写入在当前进程及指令有效期内按执行编号去重。
- 先登记下发状态再发 RPC。写入超时、回执无法验证或重启发现执行中的明细时，该目标转为待核实，不自动重发。补发前应先确认业务实际结果。部分目标失败不会回滚已成功的操作。

## 切换与验证

1. 先更新 Game，再更新 GMT 和内嵌前端。确认各节点心跳和版本后，用 `server.online`、`player.info` 验证路由，再在测试服验证写操作。Game 保留旧版显式 UID 的玩家指令入口。
2. GMT 从自己的 `servers` 集合加载区服。变更通过 `PUT /api/v1/gmt/servers` 同步至平台登录准入副本，失败后每 10 秒重试。待同步期间平台仍使用上次确认的规则。
3. 先在测试服验证维护和恢复。维护会断开已连接玩家，开服只开放准入。进程、网关路由与 Unity 注册选服列表由部署方维护。

## 测试

在 gogs 目录运行 `go test -race ./gmt/... ./game/cmd ./game/play/internal/ctl/ctl_gm ./game/actv/... ./glconf ./natsrpc/... ./conf`。前端在 `gmt/web` 运行 `npm run build`。

集成测试仅用于全新临时 MongoDB 和 NATS，分别监听本机 37117 和 34222。确认端口属于隔离实例后运行 `GMT_ISOLATED_TEST=1 go test -race ./gmt/internal -run '^TestGMTIntegration$' -count=1`。测试只写入 `gmt_test` 库，使用模拟账号平台和玩家网关，启动两个区服的三个 Game 指令进程，覆盖实时汇总、玩家定位、跨服审批、执行端返回未注册、模拟道具表重载、目标冻结和重启恢复。
