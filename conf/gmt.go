package conf

import (
	"errors"
	"regexp"
)

// GMT 由公共 LoadAndApply 入口填充，Game 仅使用其中的签名密钥。
var GMT = defaultGMT()

// defaultGMT 提供与本地启动目录一致的默认配置。
func defaultGMT() GMTConfig {
	return GMTConfig{Addr: "127.0.0.1:7100"}
}

// GMTConfig 仅保留管理服务使用的配置，凭证不通过命令行传递。
type GMTConfig struct {
	Project string `mapstructure:"-"`          // 本进程所属的项目。
	Addr    string `mapstructure:"addr"`       // HTTP 监听地址。
	Secret  string `mapstructure:"rpc_secret"` // 游戏服签名密钥。
}

// Validate 仅在 GMT 启动时检查管理凭证，Game 启动不依赖管理配置。
func (cfg GMTConfig) Validate() error {
	if !regexp.MustCompile("^[A-Z0-9][A-Z0-9_-]{0,23}$").MatchString(cfg.Project) || cfg.Addr == "" || MongoURL == "" || NatsURL == "" {
		return errors.New("invalid GMT project or connection configuration")
	}
	if len(cfg.Secret) < 32 {
		return errors.New("GMT RPC secret requires at least 32 bytes")
	}
	return nil
}
