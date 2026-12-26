package conf

import (
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/viper"
	"github.com/urfave/cli/v3"
)

var (
	// EtcdEndpoints etcd 地址（逗号分隔的命令行参数或 JSON 数组配置）
	EtcdEndpoints = []string{"127.0.0.1:2379"}

	// GateBasePort gate WebSocket 基础端口，实际端口 = GateBasePort + GateID
	GateBasePort = 8000

	// GameBasePort game gRPC 基础端口，实际端口 = GameBasePort + ServerID
	GameBasePort = 9900

	// BattleBasePort /Host 用于 Battle 服务发现地址（战斗消息仍通过 NATS）。
	BattleBasePort = 7200

	BattleHost = "127.0.0.1"

	// CrossBasePort 与 CrossHost 用于 Cross 服务发现登记地址（跨服业务消息通过 NATS）。
	CrossBasePort = 11900

	CrossHost = "127.0.0.1"

	// LadderSingleServerOnly 控制天梯赛是否仅在本服内匹配和打榜（false 为跨服共享，true 为单服隔离）。
	LadderSingleServerOnly = false

	// LogLevel 日志级别
	LogLevel = "debug"

	// GateID ，由启动参数指定，每个 gate 进程唯一
	GateID = 1

	// ServerID 区服 ID，由启动参数指定，每个 game 进程唯一
	ServerID = 1

	// ServerOpenTs 开服时间（Unix 秒），由启动参数 --server-open-ts 指定；0 表示未配置，
	// 依赖开服时间的活动（开服后 N 天）不会触发。
	ServerOpenTs int64 = 0

	// NodeId ，由启动参数指定，相同game 多节点
	NodeId = 1

	// GrpcHost game 进程对外暴露的 host（容器内需设为容器名或IP）
	GrpcHost = "127.0.0.1"

	// GrpcPortOverride 由启动参数 --port 覆盖，同一 serverID 多实例时用于区分端口。
	GrpcPortOverride = ""

	// MongoURL MongoDB 连接地址
	MongoURL = "mongodb://127.0.0.1:27017"

	// MongoUsername MongoDB 认证用户名
	MongoUsername = ""

	// MongoPassword MongoDB 认证密码
	MongoPassword = ""

	// NatsURL NATS 连接地址
	NatsURL = "nats://127.0.0.1:4222"

	// Env 当前运行环境（dev / beta / prod 等），用于加载 conf/pf.<env>.yaml
	Env = "dev"

	// DefaultPFConfigDir 默认分环境 YAML 配置目录（按启动目录下的 conf 路径读取）
	DefaultPFConfigDir = "conf"

	// PlatformHTTPURL 平台服 HTTP 连接地址（gate/game 侧使用，由 pf.<env>.yaml 加载）
	PlatformHTTPURL = "http://127.0.0.1:7000"

	// PlatformProjectID 当前游戏服/网关所属的项目 ID（由 platform.yaml 加载）
	PlatformProjectID = ""

	// PlatformAppKey 平台服务端鉴权 AppKey（由 platform.yaml 加载）
	PlatformAppKey = ""

	// PlatformAppSecret 平台服务端鉴权 AppSecret（由 platform.yaml 加载）
	PlatformAppSecret = ""

	// GameIsTest 当前游戏服是否为测试服（影响 GMT 变更是否免审批直通）
	GameIsTest = false

	// JWTSecret JWT 签名密钥
	JWTSecret = "changeme-secret"

	LogPath = ""

	//GconfDb  配置库名
	GconfDb = "gs_conf_dev"

	GconfDbUri = "mongodb://127.0.0.1:27017"
)

// ConnectionFlags returns flags shared by all service entrypoints. Values passed
// explicitly on the command line override values from --config.
func ConnectionFlags() []cli.Flag {
	return []cli.Flag{
		&cli.IntFlag{Name: "pprof-block-rate", Value: 1000000, Usage: "阻塞采样间隔（纳秒），0关闭"},
		&cli.IntFlag{Name: "pprof-mutex-fraction", Value: 100, Usage: "锁竞争采样比例，0关闭"},
		&cli.IntFlag{Name: "server-id", Usage: "server-id"},
		&cli.Int64Flag{Name: "server-open-ts", Usage: "server open time in unix seconds"},
		&cli.IntFlag{Name: "gate-id", Usage: "gate-id"},
		&cli.IntFlag{Name: "node-id", Usage: "node-id"},
		&cli.StringFlag{Name: "config", Usage: "JSON configuration file"},
		&cli.StringFlag{Name: "etcd", Usage: "etcd, comma-separated"},
		&cli.IntFlag{Name: "gate-base-port", Usage: "gate WebSocket base port"},
		&cli.IntFlag{Name: "game-base-port", Usage: "game gRPC base port"},
		&cli.IntFlag{Name: "battle-base-port", Usage: "battle service discovery base port"},
		&cli.StringFlag{Name: "battle-host", Usage: "battle service discovery host"},
		&cli.IntFlag{Name: "cross-base-port", Usage: "cross service discovery base port"},
		&cli.StringFlag{Name: "cross-host", Usage: "cross service discovery host"},
		&cli.BoolFlag{Name: "ladder-single-server", Usage: "restrict ladder matchmaking and rankings to same game server"},
		&cli.StringFlag{Name: "battle-config", Usage: "battle engine JSON config"},
		&cli.IntFlag{Name: "battle-retry-count", Usage: "battle result delivery attempts"},
		&cli.IntFlag{Name: "battle-retry-delay-ms", Usage: "battle result retry delay in milliseconds"},
		&cli.StringFlag{Name: "grpc-host", Usage: "game gRPC host"},
		&cli.StringFlag{Name: "mongo-url", Usage: "MongoDB connection URI"},
		&cli.StringFlag{Name: "mongo-username", Usage: "MongoDB authentication username"},
		&cli.StringFlag{Name: "mongo-password", Usage: "MongoDB authentication password"},
		&cli.StringFlag{Name: "nats-url", Usage: "NATS connection URI"},
		&cli.StringFlag{Name: "env", Aliases: []string{"e"}, Sources: cli.EnvVars("GOTREE_ENV"), Usage: "运行环境（如 dev / beta / prod），自动读取 conf/pf.<env>.yaml"},
		&cli.StringFlag{Name: "pf-config", Usage: "显式指定平台/GMT YAML 文件路径（覆盖 --env 自动查找）"},
		&cli.StringFlag{Name: "platform-http-url", Usage: "platform HTTP base URL"},
		&cli.StringFlag{Name: "platform-project-id", Usage: "platform project ID for isolation"},
		&cli.StringFlag{Name: "platform-app-key", Usage: "platform AppKey for HTTP auth"},
		&cli.StringFlag{Name: "platform-app-secret", Usage: "platform AppSecret for HTTP auth"},
		&cli.StringFlag{Name: "addr", Aliases: []string{"gmt-addr"}, Usage: "GMT HTTP listen address"},
		&cli.BoolFlag{Name: "game-is-test", Usage: "mark game server as test environment for GMT"},
		&cli.StringFlag{Name: "jwt-secret", Usage: "JWT signing secret"},
		&cli.StringFlag{Name: "log_path", Aliases: []string{"log-path"}, Usage: "log path"},
		&cli.StringFlag{Name: "gconf-db", Usage: "gconf-db"},
		&cli.StringFlag{Name: "gconf-db-uri", Usage: "gconf-db-uri"},
	}
}

// LoadAndApply loads --config first, then applies only explicitly supplied
// command-line connection settings, giving the command line precedence.
func LoadAndApply(c *cli.Command) error {
	GMT = defaultGMT()
	if err := loadPFConfig(c); err != nil {
		return err
	}

	if c.IsSet("etcd") {
		EtcdEndpoints = splitEndpoints(c.String("etcd"))
	}
	if c.IsSet("gate-base-port") {
		GateBasePort = c.Int("gate-base-port")
	}
	if c.IsSet("game-base-port") {
		GameBasePort = c.Int("game-base-port")
	}
	if c.IsSet("battle-base-port") {
		BattleBasePort = c.Int("battle-base-port")
	}
	if c.IsSet("battle-host") {
		BattleHost = c.String("battle-host")
	}
	if c.IsSet("cross-base-port") {
		CrossBasePort = c.Int("cross-base-port")
	}
	if c.IsSet("cross-host") {
		CrossHost = c.String("cross-host")
	}
	if c.IsSet("ladder-single-server") {
		LadderSingleServerOnly = c.Bool("ladder-single-server")
	}
	if c.IsSet("grpc-host") {
		GrpcHost = c.String("grpc-host")
	}
	if c.IsSet("mongo-url") {
		MongoURL = c.String("mongo-url")
	}
	if c.IsSet("mongo-username") {
		MongoUsername = c.String("mongo-username")
	}
	if c.IsSet("mongo-password") {
		MongoPassword = c.String("mongo-password")
	}
	if c.IsSet("nats-url") {
		NatsURL = c.String("nats-url")
	}
	if c.IsSet("platform-http-url") {
		PlatformHTTPURL = c.String("platform-http-url")
	}
	if c.IsSet("platform-project-id") {
		PlatformProjectID = c.String("platform-project-id")
	}
	if c.IsSet("platform-app-key") {
		PlatformAppKey = c.String("platform-app-key")
	}
	if c.IsSet("platform-app-secret") {
		PlatformAppSecret = c.String("platform-app-secret")
	}
	GMT.Project = strings.ToUpper(strings.TrimSpace(PlatformProjectID))
	if c.IsSet("addr") {
		GMT.Addr = c.String("addr")
	}
	if c.IsSet("game-is-test") {
		GameIsTest = c.Bool("game-is-test")
	}
	if c.IsSet("jwt-secret") {
		JWTSecret = c.String("jwt-secret")
	}
	if c.IsSet("gate-id") {
		GateID = c.Int("gate-id")
	}
	if c.IsSet("server-id") {
		ServerID = c.Int("server-id")
	}
	if c.IsSet("server-open-ts") {
		ServerOpenTs = c.Int64("server-open-ts")
	}
	if c.IsSet("node-id") {
		NodeId = c.Int("node-id")
	}
	if c.IsSet("log_path") {
		LogPath = c.String("log_path")
	}

	if c.IsSet("gconf-db-uri") {
		GconfDbUri = c.String("gconf-db-uri")
	}

	if c.IsSet("gconf-db") {
		GconfDb = c.String("gconf-db")
	}
	return nil
}

func splitEndpoints(value string) []string {
	endpoints := strings.Split(value, ",")
	for i := range endpoints {
		endpoints[i] = strings.TrimSpace(endpoints[i])
	}
	return endpoints
}

func GateAddr() string {
	return fmt.Sprintf(":%d", GateBasePort+GateID)
}

func GameAddr() string {
	return fmt.Sprintf("%s:%d", GrpcHost, GameBasePort+ServerID)
}

func BattleAddr() string {
	return fmt.Sprintf("%s:%d", BattleHost, BattleBasePort+NodeId)
}

// CrossAddr 返回注册到服务发现的跨服节点地址。
func CrossAddr() string {
	return fmt.Sprintf("%s:%d", CrossHost, CrossBasePort+NodeId)
}

func loadPFConfig(c *cli.Command) error {
	env := strings.TrimSpace(c.String("env"))
	if env == "" {
		env = "dev"
	}
	Env = env

	v := viper.New()
	if cfgFile := strings.TrimSpace(c.String("pf-config")); cfgFile != "" {
		v.SetConfigFile(cfgFile)
	} else {
		v.SetConfigName("pf." + env)
		v.SetConfigType("yaml")
		v.AddConfigPath(DefaultPFConfigDir)
	}

	if err := v.ReadInConfig(); err != nil {
		var notFound viper.ConfigFileNotFoundError
		if !c.IsSet("env") && !c.IsSet("pf-config") && errors.As(err, &notFound) {
			return nil
		}
		return err
	}

	// 容器按环境注入凭证，显式指定配置文件时只使用该文件和命令行参数。
	if !c.IsSet("pf-config") {
		prefix := "GOTREE_" + strings.ToUpper(env) + "_"
		for _, key := range []string{"platform.app_key", "platform.app_secret", "gmt.rpc_secret"} {
			name := prefix + strings.ToUpper(strings.ReplaceAll(key, ".", "_"))
			if err := v.BindEnv(key, name); err != nil {
				return fmt.Errorf("绑定环境变量 %s 失败: %w", name, err)
			}
		}
	}
	if v.IsSet("platform.http_url") {
		PlatformHTTPURL = strings.TrimSpace(v.GetString("platform.http_url"))
	}
	if v.IsSet("platform.project_id") {
		PlatformProjectID = strings.TrimSpace(v.GetString("platform.project_id"))
	}
	if v.IsSet("platform.app_key") {
		PlatformAppKey = strings.TrimSpace(v.GetString("platform.app_key"))
	}
	if v.IsSet("platform.app_secret") {
		PlatformAppSecret = strings.TrimSpace(v.GetString("platform.app_secret"))
	}
	if err := v.UnmarshalKey("gmt", &GMT); err != nil {
		return fmt.Errorf("gmt config: %w", err)
	}
	// 按完整路径读取，确保子项绑定的环境变量优先于 YAML。
	GMT.Secret = v.GetString("gmt.rpc_secret")
	if v.IsSet("gmt.is_test") {
		GameIsTest = v.GetBool("gmt.is_test")
	}
	return nil
}
