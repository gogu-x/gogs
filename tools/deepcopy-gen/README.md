# 深拷贝生成工具

递归扫描 Go 包，为标记 `// +deepcopy-gen=true` 的结构体生成深拷贝方法。包注释可使用 `// +deepcopy-gen=package`，单个结构体可通过 `// +deepcopy-gen=false` 排除。

在仓库根目录执行：

```sh
make deepcopy
make deepcopy GEN_DIR=game/play/internal/player
```

命令直接使用已编译文件，不执行编译。路径在 `config.mk` 的 `DEEPCOPY_GEN_BIN` 中配置，相对路径以仓库根目录为基准，也可填写绝对路径。移动工具后只需修改该配置；命令行也可通过同名变量覆盖。

运行 `make install-generators` 将生成器安装到 PATH 中的 `~/.local/bin`。源文件中直接声明：

```go
//go:generate deepcopy-gen
```

`go generate` 自动在源文件所在包执行，工具默认递归扫描当前目录及子包，不需要 `make -C` 或 `GEN_DIR`。例如 `go generate ./game/play/internal/player` 只处理玩家包及其子包，不再重复扫描整个 `game` 目录。要手工指定其他范围，仍可使用 `deepcopy-gen -dir 路径`。

工具在标记所在包生成 `deepcopy.go`，支持指针、映射、切片、数组及其嵌套组合。修改工具源码后，在仓库根目录执行 `go build -o tools/deepcopy-gen/deepcopy-gen ./tools/deepcopy-gen` 更新 Makefile 使用的程序。

## 公共类型引用

工具通过 `go list` 自动定位字段引用的依赖包。依赖中的结构体可以带生成标记，也可以自行实现 `func (s *T) DeepCopy() *T`，例如 `tree/task.State`。生成代码会直接调用该方法，因此指针接收者为 `nil` 时应返回 `nil`。缺少标记且没有匹配方法的结构体指针仍会报错。

直接运行工具时，可用 `-reference-dir` 指定额外的只读依赖源码目录。工具只在 `-dir` 指定的范围内生成文件。
