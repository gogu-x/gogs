package conf

import (
	"errors"
	"regexp"
)

// GMT 由公共 LoadAndApply 入口填充，Game 使用签名密钥和区服管理权限。
var GMT = defaultGMT()

// defaultGMT 提供与本地启动目录一致的默认配置。
func defaultGMT() GMTConfig {
	return GMTConfig{Addr: "127.0.0.1:7100"}
}

// GMTConfig 仅保留管理服务使用的配置，凭证不通过命令行传递。
type GMTConfig struct {
	Project   string `mapstructure:"-"`          // 本进程所属的项目。
	Addr      string `mapstructure:"addr"`       // HTTP 监听地址。
	Secret    string `mapstructure:"rpc_secret"` // 游戏服签名密钥。
	Authority bool   `mapstructure:"authority"`  // 本节点负责区服级单次指令，同一区服只应配置一个。
}

// Validate 仅在 GMT 启动时检查管理凭证，Game 启动不依赖管理配置。
func (cfg GMTConfig) Validate() error {
	if !regexp.MustCompile("^[A-Z0-9][A-Z0-9_-]{0,23}$").MatchString(cfg.Project) || cfg.Addr == "" || MongoURL == "" || NatsURL == "" {
		return errors.New("invalid GMT project or connection configuration")
	}
	if cfg.Secret == "" {
		return errors.New("未配置 gmt.rpc_secret，请为 GMT 和 Game 配置相同的签名密钥（至少 32 字节）")
	}
	if len(cfg.Secret) < 32 {
		return errors.New("gmt.rpc_secret 长度不足 32 字节，请同步更新 GMT 和 Game 的签名密钥")
	}
	return nil
}
