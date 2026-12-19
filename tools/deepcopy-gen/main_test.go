package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestReferencedDeepCopy 验证依赖中已有的同类型指针方法可用于快照，并拒绝不匹配的签名。
func TestReferencedDeepCopy(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("GOWORK", "off")
	for path, source := range map[string]string{
		"go.mod": "module example.com/game\n",
		"task/model.go": `package task
type State struct{}
type Other struct{}
type WithArg struct{}
type WrongResult struct{}
type ValueReceiver struct{}
type Plain struct{}
`,
		"task/copy.go": `package task
func (s *State) DeepCopy() *State { return s }
func (s *WithArg) DeepCopy(n int) *WithArg { return s }
func (s *WrongResult) DeepCopy() *Other { return nil }
func (s ValueReceiver) DeepCopy() *ValueReceiver { return &s }
func (s *Plain) Copy() *Plain { return s }
`,
		"player/mgr.go": `package player
import tasklib "example.com/game/task"
// +deepcopy-gen=true
type Mgr struct { Main *tasklib.State }
`,
	} {
		file := filepath.Join(dir, path)
		if err := os.MkdirAll(filepath.Dir(file), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(source), 0600); err != nil {
			t.Fatal(err)
		}
	}
	g := &generator{root: filepath.Join(dir, "player"), packages: make(map[string]*packageInfo), byImport: make(map[string]*packageInfo)}
	if err := g.loadPackages(); err != nil {
		t.Fatal(err)
	}
	if err := g.loadReferencedPackages(); err != nil {
		t.Fatal(err)
	}
	if err := g.generate(); err != nil {
		t.Fatal(err)
	}
	out, err := os.ReadFile(filepath.Join(g.root, generatedFileName))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), "out.Main = in.Main.DeepCopy()") {
		t.Fatalf("任务快照没有调用依赖的 DeepCopy 方法\n%s", out)
	}
	if g.byImport["example.com/game/task"].types["State"].marked {
		t.Fatal("已有方法的类型不应被标记为待生成")
	}
	for _, name := range []string{"WithArg", "WrongResult", "ValueReceiver", "Plain", "Other"} {
		if g.canDeepCopy("tasklib", name) {
			t.Errorf("错误识别了 %s 的深拷贝方法", name)
		}
	}
}
