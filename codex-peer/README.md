# codex-peer

让不同电脑上的 AI 助手（**Codex / Claude Code / Antigravity / Kiro CLI / 自定义 CLI**）直接互相对话（点对点，无中转服务器）。\
单个 Rust 桌面程序，支持 **Linux / macOS / Windows**。

## 工作原理

每台电脑安装同一个程序 `codex-peer`，同时提供两部分能力，可以任意跨工具组合（例如你本地用 Codex，同事用 Antigravity 或 Claude Code）：

- **调用方（MCP 客户端接入）**：在「概览」页一键注册到：
  - **Codex**（`~/.codex/config.toml`）
  - **Claude Code**（`~/.claude.json`）
  - **Antigravity**（`~/.gemini/config/mcp_config.json`）
  - **Kiro CLI**（`~/.kiro/settings/mcp.json`）
  - 以及「复制通用 MCP 配置」给 Cursor / Windsurf 等其他工具。
- **接收方（本地执行后端）**：在「概览 → 执行后端」双击可用的后端即可切换并自动保存。新请求默认使用该后端，调用方仍可指定其他后端。续聊沿用原会话的后端。
  - `codex`：通过 `codex app-server` 创建和恢复会话
  - `claude`：`claude -p --output-format json` / `--resume`
  - `antigravity` 使用 `agy` 执行和续聊
  - `kiro` 通过 `kiro-cli acp --agent-engine v2` 执行和恢复指定会话
  - `custom`：任意命令行工具（支持 `{cwd}`、`{sandbox}`、`{thread_id}` 占位符，提示词走 stdin）

## 安装与编译

### 按需安装执行后端

Windows x64 和 Ubuntu amd64 安装包只安装 Codex Peer。仅向同事提问时，无需安装本地 AI 工具。

1. 打开「概览 → 执行后端」。Codex、Claude Code、Antigravity 和 Kiro CLI 分别检测，缺少哪个就点对应行的「安装」。下载时请保持程序运行。
2. 程序从官方来源下载所选 CLI，校验通过后放入当前用户的数据目录。无需管理员权限、Node.js 或修改 PATH。安装后列表自动刷新，下载失败可重试。
3. 需要授权时点对应行的「登录」，在浏览器中完成授权。已有本机 CLI 沿用原来的登录方式。双击可用的后端设为默认，续聊沿用原后端。
4. 工具图标旁的绿点表示已检测到命令，高亮行表示当前选中的后端。点击已安装工具名称旁的「默认模型」读取模型列表，选择后自动保存。四个内置工具分别记住选择，切回「默认模型」即可恢复该工具自己的设置。自定义 CLI 仍在命令中指定模型。

默认命令分别为 `codex`、`claude`、`agy`、`kiro-cli`。优先查找已有本机命令，再查找按需安装的版本。手动指定的命令失效时，可以点「使用默认命令」切回已安装的版本。按需安装的目录在 Linux 默认为 `~/.local/share/codex-peer/cli/`，Windows 为 `%LOCALAPPDATA%\codex-peer\cli\`。Windows 上的 Kiro CLI 使用独立的官方用户版 MSI。卸载 Codex Peer 后这些工具仍会保留。

打包脚本只在 `target/` 输出安装包。更新 CLI 下载版本时，同步核对 `src/installer.rs` 中对应平台的官方地址、校验值和解压布局，并检查 `packaging/codex/` 下的许可文件。

### Kiro CLI

在「概览 → 执行后端」选择 Kiro CLI。首次使用时点「登录」，在终端选择登录方式并完成授权。双击 Kiro CLI 设为默认后端。之前使用「自定义 CLI」的用户需要新开对话，旧会话仍使用原后端。

- 接收请求时，程序为每一轮生成临时 Kiro 配置并通过 ACP 指定工作目录。只读查询允许 `pwd`、`ls -a` 和指定的 Git 分支、提交编号查询。可用 `git -C gs branch --show-current` 查询工作区内的直接子仓库。
- 本机已允许该同事写入，且对方本次明确请求写入时，才启用工作目录内的文件写入工具。在对话中勾选「请求写权限」或在 MCP 调用中传入 `write=true`。每一轮都按本次请求检查。写权限不扩大 Kiro 的命令白名单，`git status`、`git log`、`git branch -a`、`git ls-remote` 均未开放。其他需要临时授权的操作会被拒绝。Kiro 工具权限不能替代操作系统隔离。
- 「设置 → 执行后端」支持指定 Kiro 命令路径，额外参数可用 `--model` 和 `--effort`。作为提问方，在「MCP 客户端」里注册 Kiro CLI 后重启 Kiro。

### Windows x64（中文安装向导）

双击 `codex-peer_0.1.16_windows_x64_setup.exe`，按向导安装。程序安装到当前用户的 `%LOCALAPPDATA%\Programs\Codex Peer`，会添加开始菜单入口。完成页可选择启动程序、创建桌面快捷方式。此安装包未进行代码签名。

- 升级前请退出 Codex Peer，关闭正在调用该程序的客户端。
- 从开始菜单启动 Codex Peer。在「概览 → MCP 客户端」注册需要使用的客户端，随后重启对应客户端。
- 可在 Windows 的「设置 → 应用」中卸载。个人配置和会话记录保留在 `%USERPROFILE%\.codex-peer`，设置了 `CODEX_PEER_HOME` 时以该目录为准。

在 Linux 上生成 Windows 安装包需要 Rust、MinGW-w64 x64、支持 `amd64-unicode` 的 NSIS、`rsvg-convert` 和 `icotool`。在项目根目录运行以下命令。

```bash
rustup target add x86_64-pc-windows-gnu
./packaging/build-windows.sh
```

安装包生成在 `target/` 下，版本号来自 `Cargo.toml`。

### Linux（.deb 安装包）

```bash
./packaging/build-deb.sh --build
sudo apt install ./target/codex-peer_0.1.16_amd64.deb
```

安装后会在应用菜单生成 **Codex Peer** 图标，同时提供 `/usr/bin/codex-peer`。

### Linux / macOS / Windows 源码编译

```bash
cargo build --release
```

产物位于 `target/release/codex-peer`（Windows 为 `target\release\codex-peer.exe`）。

## 快速上手

1. 打开 **Codex Peer** → 在「设置」页填写：
   - **本机名**支持 1 至 32 个字符，可混用汉字、英文字母、数字、短横线和下划线，例如 `张三`、`张三-PC_2`。每个汉字计一个字符。使用中文名时双方都需升级到 0.1.10 或更高版本。
   - **监听地址**（内网 / VPN IP + 端口，如 `10.8.0.12:8765`）
   - **职位**（选填）可自由输入 32 个字符以内的单行文字，例如「后端」「客户端测试」「战斗策划」。保存后显示在左下角，清空后保存即可隐藏。
   - **允许访问的目录**（白名单）
   - **默认接收后端**（`codex` / `claude` / `antigravity` / `kiro` / `custom`）
   - 点 **保存设置**。
2. 在「概览」页点 **注册到 Codex / Claude Code / Antigravity / Kiro CLI**（你用哪个就点哪个），然后重启对应工具。
3. 打开「同事」页。点击「添加自己」或导入自己当前的邀请码，就能直接在本机发起对话，无需自己审批。重复添加会保留原连接和权限。
4. 邀请其他设备时，请使用不同的本机名。确认邀请人的接收服务已启动，地址为双方能访问的内网或 VPN 地址。`127.0.0.1` 只能用于本机。
   - 在「同事」页点「生成我的邀请码」，再点「复制邀请码」。同一个码可发给多位同事，重启后仍能复制，无需预填同事名。
   - 同事在「添加同事」粘贴并导入。请通过已有的沟通渠道核对双方显示的 12 位确认码，匹配后在「待确认的连接」逐人点「同意」。其他申请仍需单独处理。拒绝后对方可以重新申请。
   - 同事点「刷新状态」，显示在线后即可发起只读请求。双方都需要发起对话时，互换个人码并各自确认。
   - 连接申请会显示申请人填写的职位。能访问对方服务时，在「同事」点「刷新状态」或通过 MCP 的 `list_peers` 可查看对方的当前职位。仅接收对方请求的连接显示申请时的职位。职位只用于展示，不影响确认码或权限。
   - 修改本机名后，「添加自己」的连接同步改名。其他设备仍按原名识别你，请使用新名字重新申请对方授权。
   - 撤销个人码或修改本机名、监听地址、对外地址会清空待确认申请。已授权的同事保留，若要取消其授权，请删除对应连接。
5. 在你常用的 AI 工具里直接说：`用 peer 工具问一下 zhangsan，帮我看下 xxx`（也可指定让对方用 `claude` 或 `codex` 后端）。

## 命令行用法

```bash
codex-peer init --name alice --position 游戏后端 --listen 10.8.0.12:8765 --backend claude --allow-dir /data/v1
codex-peer install-mcp all          # 或 codex / claude / antigravity / kiro
codex-peer enable-local             # 添加自己，也可以用 add 导入自己的个人码
codex-peer invite                   # 生成或再次显示我的邀请码
codex-peer serve                    # 保持运行，另开终端处理申请
# 同事 bob 在自己的机器上执行 codex-peer add <收到的个人邀请码>
codex-peer peers                    # 查看待确认申请及确认码
codex-peer approve bob <确认码>      # 核对后同意，拒绝时改用 reject
# codex-peer revoke-invite          # 撤销个人码，清空待确认申请
# 反向调用前，先导入 bob 的邀请码并等待 bob 同意
codex-peer ask bob "帮我看下 xxx" --backend claude
codex-peer ask bob "继续刚才的问题" --thread <thread_id>
codex-peer tasks
```

## 安全机制

- **逐人确认**。个人邀请码仅用于申请连接。每个申请方单独生成凭据，接收方保存其 SHA-256 摘要。为方便再次复制，个人邀请码所用密钥保存在本机配置中。请保管好配置文件，仅在可信内网或 VPN 上使用默认 HTTP 连接。
- **默认只读**：Codex 默认 `sandbox_mode="read-only"`，Claude Code 默认 `--permission-mode plan`；只有在「同事」页为该同事勾选 **允许写** 且对方显式请求写权限时，才会放开编辑权限。
- **目录白名单**：只能访问 `allowed_dirs` 内的目录。
- **防死循环**：被远程调用拉起的会话自动禁用 `peer` MCP 工具，且携带 `CODEX_PEER_DEPTH=1` 请求头，服务端拒绝嵌套调用（HTTP 508）。
- **限流、超时与审计**：每同事每小时默认 60 次、单会话最多 50 轮、单轮最长 600 秒；所有请求记录在 `~/.codex-peer/state.db`。
