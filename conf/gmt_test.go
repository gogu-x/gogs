package conf

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/urfave/cli/v3"
)

// TestGMTStartupFlags 验证 Game、GMT 复用相同配置文件和命令行覆盖规则。
func TestGMTStartupFlags(t *testing.T) {
	prev, project, env, test := GMT, PlatformProjectID, Env, GameIsTest
	t.Cleanup(func() { GMT, PlatformProjectID, Env, GameIsTest = prev, project, env, test })
	file := filepath.Join(t.TempDir(), "pf.yaml")
	secret := strings.Repeat("c", 32)
	data := fmt.Sprintf("platform:\n  project_id: g1\ngmt:\n  is_test: true\n  authority: true\n  addr: 127.0.0.1:7109\n  rpc_secret: %s\n", secret)
	if err := os.WriteFile(file, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	run := func(name string, args ...string) {
		t.Helper()
		cmd := &cli.Command{Name: name, Flags: ConnectionFlags(), Action: func(_ context.Context, c *cli.Command) error { return LoadAndApply(c) }}
		if err := cmd.Run(context.Background(), append([]string{name, "--pf-config", file}, args...)); err != nil {
			t.Fatal(err)
		}
	}
	run("game")
	if !GameIsTest || !GMT.Authority || GMT.Project != "G1" || GMT.Secret != secret || GMT.Addr != "127.0.0.1:7109" {
		t.Fatal("game configuration mismatch")
	}
	run("gmt", "--platform-project-id", "G2", "--addr", "127.0.0.1:7111")
	if GMT.Project != "G2" || GMT.Addr != "127.0.0.1:7111" || GMT.Secret != secret {
		t.Fatal("GMT override mismatch")
	}
	if err := GMT.Validate(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("platform:\n  project_id: g3\n"), 0600); err != nil {
		t.Fatal(err)
	}
	run("game")
	if GMT.Authority || GMT.Secret != "" || GMT.Validate() == nil {
		t.Fatal("unexpected credential reuse")
	}
}

// TestGMTEnvironmentFile 验证容器工作目录下按环境选择配置，显式环境缺失时必须报错。
func TestGMTEnvironmentFile(t *testing.T) {
	prev, project, env, test := GMT, PlatformProjectID, Env, GameIsTest
	t.Cleanup(func() { GMT, PlatformProjectID, Env, GameIsTest = prev, project, env, test })
	t.Chdir(t.TempDir())
	if err := os.Mkdir("conf", 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"dev", "beta", "prod"} {
		if err := os.WriteFile(filepath.Join("conf", "pf."+name+".yaml"), []byte("platform:\n  project_id: "+name+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	run := func(args ...string) error {
		cmd := &cli.Command{Name: "gmt", Flags: ConnectionFlags(), Action: func(_ context.Context, c *cli.Command) error { return LoadAndApply(c) }}
		return cmd.Run(context.Background(), append([]string{"gmt"}, args...))
	}
	t.Setenv("GOTREE_ENV", "beta")
	if err := run(); err != nil || GMT.Project != "BETA" {
		t.Fatal("GOTREE_ENV", GMT.Project, err)
	}
	if err := run("--env", "prod"); err != nil || GMT.Project != "PROD" {
		t.Fatal("--env", GMT.Project, err)
	}
	if err := run("--env", "prod", "--pf-config", "conf/pf.dev.yaml"); err != nil || GMT.Project != "DEV" {
		t.Fatal("--pf-config", GMT.Project, err)
	}
	if err := run("--env", "missing"); err == nil {
		t.Fatal("missing environment was ignored")
	}
	t.Setenv("GOTREE_ENV", "dev")
	if err := run(); err != nil || GMT.Project != "DEV" {
		t.Fatal("dev", GMT.Project, err)
	}
}

// TestBetaCredentials 验证容器密钥仅覆盖所属环境，切换环境后不沿用。
func TestBetaCredentials(t *testing.T) {
	prev, env, key, secret := GMT, Env, PlatformAppKey, PlatformAppSecret
	t.Cleanup(func() { GMT, Env, PlatformAppKey, PlatformAppSecret = prev, env, key, secret })
	t.Chdir(t.TempDir())
	if err := os.Mkdir("conf", 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"dev", "beta"} {
		data := []byte("platform:\n  app_key: ''\n  app_secret: ''\ngmt:\n  rpc_secret: ''\n")
		if err := os.WriteFile(filepath.Join("conf", "pf."+name+".yaml"), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("GOTREE_BETA_PLATFORM_APP_KEY", "test-key")
	t.Setenv("GOTREE_BETA_PLATFORM_APP_SECRET", "test-secret")
	t.Setenv("GOTREE_BETA_GMT_RPC_SECRET", strings.Repeat("x", 64))
	for _, name := range []string{"beta", "dev"} {
		t.Setenv("GOTREE_ENV", name)
		cmd := &cli.Command{Name: "game", Flags: ConnectionFlags(), Action: func(_ context.Context, c *cli.Command) error {
			return LoadAndApply(c)
		}}
		if err := cmd.Run(context.Background(), []string{"game"}); err != nil {
			t.Fatal(err)
		}
		if name == "beta" && (PlatformAppKey != "test-key" || PlatformAppSecret != "test-secret" || GMT.Secret != strings.Repeat("x", 64)) {
			t.Fatal("beta 凭证没有加载")
		}
		if name == "dev" && (PlatformAppKey != "" || PlatformAppSecret != "" || GMT.Secret != "") {
			t.Fatal("开发环境误用了 beta 凭证")
		}
	}
}

// TestLocalGMTSecret 验证本机密钥仅补足开发环境的默认配置，且不会覆盖外部提供的密钥。
func TestLocalGMTSecret(t *testing.T) {
	prev, env := GMT, Env
	t.Cleanup(func() { GMT, Env = prev, env })
	t.Chdir(t.TempDir())
	if err := os.Mkdir("conf", 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"dev", "beta", "prod"} {
		t.Setenv("GOTREE_"+strings.ToUpper(name)+"_GMT_RPC_SECRET", "")
		if err := os.WriteFile("conf/pf."+name+".yaml", []byte("gmt:\n  rpc_secret: ''\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	check := func(service, env, want string, flags ...string) {
		t.Helper()
		cmd := &cli.Command{Name: service, Flags: ConnectionFlags(), Action: func(_ context.Context, c *cli.Command) error { return LoadAndApply(c) }}
		if err := cmd.Run(context.Background(), append([]string{service, "--env", env}, flags...)); err != nil {
			t.Fatal(err)
		}
		if GMT.Secret != want {
			t.Fatalf("%s %s 读取了错误的密钥来源", service, env)
		}
	}
	check("gmt", "dev", "")
	local := strings.Repeat("l", 64)
	if err := os.WriteFile("conf/.env", []byte("GOTREE_DEV_GMT_RPC_SECRET="+local+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	check("gmt", "dev", local)
	check("game", "dev", local)
	check("gate", "dev", "")
	check("gmt", "dev", "", "--pf-config", "conf/pf.dev.yaml")
	check("gmt", "beta", "")
	check("gmt", "prod", "")
	file := strings.Repeat("f", 64)
	if err := os.WriteFile("conf/pf.dev.yaml", []byte("gmt:\n  rpc_secret: '"+file+"'\n"), 0600); err != nil {
		t.Fatal(err)
	}
	check("gmt", "dev", file)
	external := strings.Repeat("e", 64)
	t.Setenv("GOTREE_DEV_GMT_RPC_SECRET", external)
	check("game", "dev", external)
}
