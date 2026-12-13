# 独立 GMT

每个项目独立部署一个内嵌前端的 GMT 服务，使用独立的访问地址和凭证。同机部署多个项目时分别设置不同的 gmt.addr 端口。每个项目部署一个 GMT 进程，统一管理该项目的全部区服。Game 不再启动 GMT HTTP 端口。入口为 gmt/main.go。旧版单服资源和任务不会自动导入。

## 代码入口

- gmt/internal/actor.go 和 handle.go 定义唯一的业务 Actor 和消息注册。router.go 负责鉴权与 HTTP 转发。
- handle_server.go、handle_player.go、handle_task.go 和 handle_node.go 分别处理区服、玩家、审批调度和节点状态。repository.go 负责存储。
- Game 侧由 game/cmd 接收指令，双方共用 natsrpc 的请求、异步回调和超时机制。natsrpc/gmt.go 仅负责项目身份和消息签名。协议源文件为 protocol/sspb/gmt.proto。
- GMT 和 Game 需要配套更新。若不同项目使用相同区服号和节点号，请隔离各项目的 NATS 账户或实例，避免通用 Game 主题重叠。

## 启动

在 gogs 目录执行 `make gmt`。该目标按 gmt/web/package-lock.json 安装依赖，执行类型检查和 Vite 构建，再把 gmt/web/dist 嵌入 Go 可执行文件。Windows 使用 `./bin/gmt.exe --env dev` 启动，Linux 使用 `./bin/gmt --env prod`。部署只需程序和对应配置，前端更新后重新打包。单独 go build 不会刷新页面，缺少 dist 时只有后端 API 可用。

GMT 和 Game 均使用 conf.ConnectionFlags 和 conf.LoadAndApply。配置文件默认为 conf/pf.<env>.yaml，可通过 --pf-config 指定。项目编号取自 platform.project_id。命令行的 --platform-project-id 和 --addr 优先于文件中的对应字段。MongoDB 和 NATS 使用公共参数 --mongo-url、--mongo-username、--mongo-password 和 --nats-url，日志目录使用 --log_path。

在对应环境的配置文件中合并以下字段。空凭证仅作示例，启动 GMT 前应在本地填写，不提交真实凭证。旧版 GMT 专用环境变量已停止读取。

```yaml
platform:
  project_id: G1
  http_url: "http://127.0.0.1:7000"
  app_key: ""
  app_secret: ""
gmt:
  addr: "127.0.0.1:7100"
  rpc_secret: ""
```

保留 Game 原有的 gmt.is_test 值。Game 侧只需配置和 GMT 相同的 gmt.rpc_secret，无需分发操作和审批凭证。GMT 仅连接自己的 gmt_<小写项目编号> 库，不需要平台库或游戏库权限。

gmt.rpc_secret 至少 32 字节，仅供 GMT 与 Game 通信。操作和审批权限由项目中心分配，同一项目两种权限互斥。Game 的 game/cmd 通过现有 natsrpc 连接订阅命令，GMT 离线不会阻塞 Game 启动。Game 未设置内部密钥时不接收指令和维护通知。不同项目若区服号相同，需隔离游戏库。

登录项目中心后点击对应项目的 GMT。项目中心为各项目配置独立的 GMT 站点地址。页面通过 GET /api/v1/gmt/project 获取项目编号，链接附带的 project 仅用于核对项目。所有管理请求使用同源地址并验证管理凭证。公网部署应通过 HTTPS 访问。GET /healthz 只检查进程响应。

开发热更新可在 gogs/gmt/web 执行 `npm run dev`，打开 `http://localhost:5175/`。开发代理默认连接本机 7100，可在该目录 .env.local 设置 VITE_GMT_API 后重启 Vite。

## 按需查询

平台连接复用 platform.http_url、platform.project_id、platform.app_key 和 platform.app_secret。服务端凭证必须与账号平台对应项目一致。GMT 通过项目握手获取 gmt 范围的服务令牌，浏览器使用项目中心一次性票据兑换的项目会话。

进入玩家管理不会下载账号列表。输入完整账号或指定 UID（最多 50 个）后，GMT 调用账号平台 POST /api/v1/gmt/lookup 获取归属，再通过 NATS 向对应 Game 发送 player.info。节点不可用时仅显示账号归属。提交指令前会再次核对所有目标的 UID 和区服。

## 指令

在玩家管理页选择一名或多名玩家，填写单行指令和原因，预览目标后提交。GMT 只检查指令格式和目标归属，分发到目标区服。游戏服在玩家 Actor 内解析参数、校验并返回结果。仅支持已实现的游戏指令，不执行系统命令。GMT 不读取道具配置和玩家背包。

| 指令示例 | 游戏服行为 |
| --- | --- |
| `player.info` | 查询玩家 UID、名称和等级 |
| `asset.adjust 2001 5` | 为每名玩家增加 5 个编号为 2001 的普通资源 |
| `asset.adjust 2001 -5 25` | 仅当执行时余额为 25 才扣除 5 个 |

资源编号和数量由 Game 按实际配置校验。省略最后一个预期余额参数时，按执行时的余额增减。旧版本已审批任务保留原有余额条件。新任务接口使用 command、rows（uid 和 sid）及 reason，更新时需同时部署 GMT Web、GMT 服务和 Game。

## 切换与验证

1. GMT 从自己的数据库加载区服，可独立启动和创建区服。旧平台目录如需保留，请单独迁移。心跳仅带在线人数，查询时按 UID 定位。多节点下发指令前必须收到所有有效节点的回复并确认唯一归属，归属不明时等待后续调度。Game 与 GMT 需同步升级。
2. 区服变更保存到 GMT 库的 servers 集合，再通过 PUT /api/v1/gmt/servers 同步平台登录准入副本。失败时每 10 秒重试。显示待同步期间，平台仍使用上次确认的规则。Game 每 3 秒上报节点状态，超过 12 秒无心跳的节点不参与任务。配套部署 Game 和 GMT 前端。
3. 先在测试服验证维护和恢复。维护会断开已连接玩家。开服只开放准入，不负责启动进程、部署或变更网关路由。Unity 注册选服列表仍需与实际区服一致。
4. 在测试角色发送 player.info 并查看回执。提交时核对预览，执行时再由玩家 Actor 校验并存盘。只有目录和节点均为测试服时可免审批。跨服任务按角色独立执行，部分失败不会回滚成功项。节点不可用或无法唯一确定角色归属时延后执行。GMT 在下发前保存目标状态。指令超时、回执无效或下发过程中重启时，已下发的目标标记为待核实，不自动重发。请先核实实际执行情况再决定是否补发。
5. 任务和审计保存在 gmt_<小写项目编号> 库。当前每项目只运行一个 GMT 实例。快照会返回整个项目的角色和任务，大规模部署前需评估全量读取和响应大小。

## 测试

在 gogs 目录运行 `go test ./gmt/... ./game/cmd ./game/play/internal/ctl/ctl_gm`。集成测试只用于全新临时 MongoDB 和 NATS，分别监听本机 37117 和 34222，确认端口对应隔离实例后设置 GMT_ISOLATED_TEST=1 并运行 `go test ./gmt/internal -run TestGMTIntegration -count=1`。该测试只写入 gmt_test 库，使用模拟账号平台 HTTP 接口，启动两个区服的三个独立游戏节点测试进程，使用实际的 game/cmd 和 natsrpc，玩家网关由测试替身提供。
