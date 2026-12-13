# Docker 部署

## Jenkins 单镜像

Jenkins 从 gogs 分支构建 `all.Dockerfile`。Node 构建 GMT 前端，Go 将生成的 dist 内嵌到 GMT。最终镜像通过 `--service-type` 选择 battle、game、gate 或 gmt。账号平台在独立的 platform/server 部署。构建和运行都不需要将其源码复制到 gogs。

## 环境打包

Jenkins 构建参数 `ENV` 选择 dev、beta 或 prod，默认 dev。Jenkins 直接从所选分支的 conf 目录复制文件，无需配置 Jenkins 文件凭证。请确保构建分支中存在对应文件，且平台和 GMT 的凭证均已配置。文件缺失或为空时构建失败。

| ENV | 源文件 | 镜像内路径 |
| --- | --- | --- |
| dev | conf/pf.dev.yaml | /app/conf/pf.dev.yaml |
| beta | conf/pf.beta.yaml | /app/conf/pf.beta.yaml |
| prod | conf/pf.prod.yaml | /app/conf/pf.prod.yaml |

本机也可运行 `docker build -f all.Dockerfile --build-arg PF_ENV=dev -t gotree/gogs-all:local-dev .`。最终镜像仅复制所选环境的 YAML。程序按镜像的 GOTREE_ENV 自动加载，部署时无需额外挂载或指定 --env。不要用其他环境覆盖该值。更换配置需重新构建。Jenkins 校验文件摘要和环境一致性，标签格式为 `分支-环境-提交短哈希` 和 `分支-环境-latest`。

**配置文件中的明文凭证会进入镜像和 Jenkins 归档。构建上下文及缓存可能包含多个环境的配置。** 限制构建代理、分支选择、凭证及归档下载权限。只允许受信任的代码构建，尤其是生产环境。默认关闭 Docker Hub 推送，确认目标仓库为私有后才勾选 PUSH_IMAGE。归档可用 `docker load -i gogs-版本.tar.gz` 导入。

容器内的 127.0.0.1 指向容器自身，平台 HTTP、MongoDB 和 NATS 必须使用容器可访问的地址。详见 [GMT 配置](gmt/README.md)。

```sh
docker run --rm --network gotree_default -p 127.0.0.1:7100:7100 \
  "xiaoguyun/gogs-all:$VERSION" --service-type gmt --addr :7100 \
  --mongo-url "$MONGO_URL" --nats-url "$NATS_URL"
```

## 本地 Compose

将 `.env.example` 复制为 `.env`，填写 MongoDB 凭证和 GOTREE_ENV（默认 dev），准备对应的 `conf/pf.<环境>.yaml`。Compose 构建时将 GOTREE_ENV 作为 PF_ENV 传入 Dockerfile。四个服务共用 `gotree/gogs-all:<APP_IMAGE_TAG>-<GOTREE_ENV>`。请先准备游戏配置数据。

```sh
docker compose --env-file .env build gmt
docker compose --env-file .env up -d --no-build
docker compose --env-file .env ps
docker compose --env-file .env logs --tail=100 gate game-1 battle-1 gmt
```

## 区服游戏时间

Game、Battle 和 Gate 按各自的 `--server-id` 读取 etcd 中的 `/time/{serverID}`，区服 ID 默认为 `1`。偏移量是相对系统时间的有符号十进制秒数。以区服 `101` 为例，`86400` 快进一天，`-3600` 回拨一小时。删除键或写入 `0` 时恢复系统时间。

三个服务启动时先加载偏移，运行中监听变更，无需重启。初始读取失败或偏移无效时退出启动流程，运行时遇到无效值会保留上次有效偏移。活动、每日刷新和玩家事件使用游戏时间。限流、存盘间隔和战斗演出等待使用实际经过时间。

默认按 `go.mod` 中锁定的 Tree `v0.6.0` 构建。本地联调可通过 Go workspace 引入同级的 `tree` 仓库。

## 服务注册

Game 和 Battle 分别注册到 `/services/Game/{serverID}/{nodeID}` 和 `/services/Battle/{serverID}/{nodeID}`。Gate 通过 Game 的注册记录查找节点地址。
