//! Kiro CLI 的 ACP 会话。每轮独立启动，权限取本次请求，不沿用上次的可写设置。
use crate::executor::TurnResult;
use anyhow::{bail, ensure, Context, Result};
use serde_json::{json, Value};
use std::io::{BufRead, Write};
use std::path::Path;

const AGENT: &str = "codex-peer-workspace";
pub const ARGS: &[&str] = &["acp", "--agent-engine", "v2", "--agent", AGENT];

pub fn check_args(args: &[String]) -> Result<()> {
    for pair in args.chunks(2) {
        ensure!(
            pair.len() == 2
                && matches!(pair[0].as_str(), "--model" | "--effort")
                && !pair[1].is_empty()
                && !pair[1].starts_with('-'),
            "Kiro 额外参数只支持 --model 名称 和 --effort 级别"
        );
    }
    Ok(())
}

// 启动目录承载临时规则，实际工作目录通过 session/new 或 session/load 指定。
pub fn profile(cwd: &Path, sandbox: &str) -> Result<tempfile::TempDir> {
    let root = dunce::canonicalize(cwd)?;
    let path = root
        .to_str()
        .context("Kiro 工作目录需要有效的 UTF-8 路径")?
        .replace('\\', "/");
    ensure!(
        !path.contains(['*', '?', '[', ']', '{', '}']),
        "Kiro 工作目录不能包含通配符"
    );
    let mut repos = vec![String::from(r"\.")];
    for entry in std::fs::read_dir(&root)?.flatten() {
        let name = entry.file_name().to_string_lossy().into_owned();
        if entry.file_type().is_ok_and(|t| t.is_dir())
            && entry.path().join(".git").exists()
            && !name.starts_with(['.', '-'])
            && name.bytes().all(|c| c.is_ascii_alphanumeric() || b"-_.".contains(&c))
        {
            repos.push(name.replace('.', r"\."));
        }
    }
    let git = format!(
        r"^git( -C ({}))? (branch --show-current|rev-parse --abbrev-ref HEAD|rev-parse --show-toplevel|rev-parse --short HEAD|symbolic-ref --short HEAD)$",
        repos.join("|")
    );
    let files = json!({
        "allowedPaths": [format!("{path}/**")],
        "deniedPaths": ["**/.git/**","**/.kiro/**","**/.codex/**","**/.aws/**","**/.ssh/**","**/.env*","**/*.pem","**/*.key"]
    });
    let mut agent = json!({
        "name": AGENT,
        "description": "Codex Peer 工作区助手",
        "prompt": "限当前工作目录。查询分支时使用 shell 分别执行单条命令，先 ls -a，再对各仓库执行 git -C 子目录名 branch --show-current。当前仓库用 git branch --show-current。除 pwd、ls 和查询当前分支、仓库根目录、HEAD 短哈希外，不执行其他命令。不要拼接命令或使用脚本。如果要求查询提交列表、所有分支、工作区状态或远端信息，只返回已核实的部分，并说明本机未授权的查询。",
        "includeMcpJson": false, "resources": [], "allowedTools": [],
        "tools": ["read", "grep", "glob", "shell"],
        "toolsSettings": {
            "shell": {"autoAllowReadonly":false,"allowedCommands":["^pwd$", "^ls( -(a|l|la|al|1))?$",git]},
            "read": files, "grep": files, "glob": files
        }
    });
    if sandbox == "workspace-write" {
        agent["tools"].as_array_mut().unwrap().push(json!("write"));
        agent["toolsSettings"]["write"] = files;
    }
    let tmp = tempfile::tempdir()?;
    let dir = tmp.path().join(".kiro/agents");
    std::fs::create_dir_all(&dir)?;
    std::fs::write(dir.join(format!("{AGENT}.json")), serde_json::to_vec(&agent)?)?;
    Ok(tmp)
}

fn send(out: &mut impl Write, msg: Value) -> Result<()> {
    writeln!(out, "{msg}")?;
    out.flush()?;
    Ok(())
}

// 错误会回传给发起方，只记录操作类型，不转发命令参数、路径或工具输出。
fn permission_label(call: &Value) -> &'static str {
    let command = call["rawInput"]["command"].as_str().or_else(|| call["title"].as_str());
    if let Some(command) = command {
        let mut words = command.split_whitespace();
        if words.next() == Some("git") {
            let mut sub = words.next();
            if sub == Some("-C") {
                words.next();
                sub = words.next();
            }
            return match sub {
                Some("ls-remote") => "git ls-remote",
                Some("status") => "git status",
                Some("branch") => "git branch",
                Some("log") => "git log",
                Some("diff") => "git diff",
                Some("show") => "git show",
                _ => "Git 命令",
            };
        }
    }
    match call["kind"].as_str() {
        Some("read") => "文件读取",
        Some("search") => "文件搜索",
        Some("edit" | "delete" | "move") => "文件修改",
        Some("execute") => "命令执行",
        _ => "工具调用",
    }
}

fn check_stop(reason: &Value, denied: &[&str]) -> Result<()> {
    match reason.as_str() {
        Some("end_turn") => Ok(()),
        Some("refusal" | "cancelled") if !denied.is_empty() => bail!(
            "Kiro 本轮中断。接收端的工具权限未允许以下操作：{}。文件写入和命令执行权限分别控制。",
            denied.join("、")
        ),
        Some("refusal") => bail!("Kiro 拒绝了本轮请求（refusal），本轮未拦截工具授权请求。"),
        Some("cancelled") => bail!("Kiro 取消了本轮请求"),
        Some("max_tokens") => bail!("Kiro 回复达到长度上限，请缩小问题范围"),
        Some("max_turn_requests") => bail!("Kiro 本轮达到请求次数上限，请拆分任务"),
        _ => bail!("Kiro 回复中断，未识别的结束原因"),
    }
}

pub fn converse(
    mut input: impl BufRead,
    mut out: impl Write,
    cwd: &Path,
    prompt: &str,
    thread: Option<&str>,
) -> Result<TurnResult> {
    let mut turn = TurnResult::default();
    let mut denied = Vec::new();
    let mut session = json!({"cwd":cwd,"mcpServers":[]});
    let method = if let Some(id) = thread {
        uuid::Uuid::parse_str(id).context("Kiro 会话编号无效")?;
        session["sessionId"] = json!(id);
        "session/load"
    } else {
        "session/new"
    };
    for (id, method, params) in [
        (1, "initialize", json!({"protocolVersion":1,"clientCapabilities":{}})),
        (2, method, session),
        (3, "session/prompt", json!({"prompt":[{"type":"text","text":prompt}]})),
    ] {
        let mut params = params;
        if id == 3 {
            params["sessionId"] = json!(turn.thread_id);
        }
        send(
            &mut out,
            json!({"jsonrpc":"2.0","id":id,"method":method,"params":params}),
        )?;
        loop {
            let mut line = String::new();
            ensure!(
                input.read_line(&mut line)? > 0,
                "Kiro 会话连接中断，请检查登录状态及 CLI 版本"
            );
            let v: Value = serde_json::from_str(&line).context("无法解析 Kiro ACP 响应")?;
            if let Some(event) = v["method"].as_str() {
                if event == "session/request_permission" {
                    // 只归因于本次请求，忽略加载历史会话时的事件。
                    let params = &v["params"];
                    if id == 3 && (params["sessionId"].is_null() || params["sessionId"] == turn.thread_id) {
                        let label = permission_label(&params["toolCall"]);
                        if !denied.contains(&label) {
                            denied.push(label);
                        }
                    }
                    // 超出预设范围的操作一律拒绝，不能替本机用户同意。
                    send(
                        &mut out,
                        json!({"jsonrpc":"2.0","id":v["id"],"result":{"outcome":{"outcome":"cancelled"}}}),
                    )?;
                } else if event == "session/update" && id == 3 && v["params"]["sessionId"] == turn.thread_id {
                    // session/load 会回放历史，此处只收本轮输出。
                    let update = &v["params"]["update"];
                    match update["sessionUpdate"].as_str() {
                        Some("agent_message_chunk") => {
                            if let Some(s) = update["content"]["text"].as_str() {
                                turn.reply.push_str(s);
                            }
                        }
                        Some("tool_call_update") if update["status"] == "completed" => {
                            if let Some(cmd) = update["rawInput"]["command"].as_str() {
                                turn.commands.push(cmd.to_owned());
                            }
                            if update["kind"] == "edit" {
                                if let Some(path) = update["rawInput"]["path"].as_str() {
                                    turn.files.push(path.to_owned());
                                }
                            }
                        }
                        _ => {}
                    }
                } else if v.get("id").is_some() {
                    send(
                        &mut out,
                        json!({"jsonrpc":"2.0","id":v["id"],"error":{"code":-32601,"message":"Unsupported method"}}),
                    )?;
                }
                continue;
            }
            if v["id"] != id {
                continue;
            }
            if let Some(err) = v.get("error") {
                bail!(
                    "Kiro {method} 失败：{}",
                    err["message"].as_str().unwrap_or("请检查登录与会话状态")
                );
            }
            let result = &v["result"];
            if id == 2 {
                ensure!(
                    result["modes"]["currentModeId"] == AGENT,
                    "未加载 Kiro 专用权限配置，已停止请求"
                );
                let sid = thread
                    .or_else(|| result["sessionId"].as_str())
                    .context("Kiro 未返回会话编号")?;
                uuid::Uuid::parse_str(sid).context("Kiro 会话编号无效")?;
                turn.thread_id = sid.into();
            } else if id == 3 {
                check_stop(&result["stopReason"], &denied)?;
            }
            break;
        }
    }
    turn.reply = turn.reply.trim().to_string();
    ensure!(!turn.reply.is_empty(), "Kiro 未返回文本回复");
    Ok(turn)
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::config::Config;
    use crate::executor::Executor;
    use std::time::Duration;

    #[test]
    fn kiro_preserves_old_configs_and_restricts_flags() {
        let cfg: Config = toml::from_str("default_backend = 'custom'").unwrap();
        assert_eq!(cfg.kiro_bin, "kiro-cli");
        assert_eq!(cfg.default_backend, "custom");
        assert!(check_args(&["--model".into(), "auto".into(), "--effort".into(), "low".into()]).is_ok());
        assert!(check_args(&["--agent".into(), "other".into()]).is_err());
        assert!(check_args(&["--trust-all-tools".into()]).is_err());
    }

    #[test]
    fn profile_uses_only_the_current_turn_permissions() -> Result<()> {
        let workspace = tempfile::tempdir()?;
        for mode in ["workspace-write", "read-only"] {
            let tmp = profile(workspace.path(), mode)?;
            let v: Value = serde_json::from_slice(&std::fs::read(
                tmp.path().join(".kiro/agents/codex-peer-workspace.json"),
            )?)?;
            assert_eq!(
                v["tools"].as_array().unwrap().contains(&json!("write")),
                mode == "workspace-write"
            );
            assert_eq!(v["includeMcpJson"], false);
            assert_eq!(v["toolsSettings"]["shell"]["autoAllowReadonly"], false);
        }
        assert!(!workspace.path().join(".kiro").exists());
        Ok(())
    }

    #[test]
    fn resume_skips_old_output_and_denies_unapproved_tools() -> Result<()> {
        let sid = uuid::Uuid::new_v4().to_string();
        let message = |text: &str| json!({"method":"session/update","params":{"sessionId":sid,"update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":text}}}});
        let input = [
            json!({"id":1,"result":{}}),
            message("old"),
            json!({"id":2,"result":{"modes":{"currentModeId":AGENT}}}),
            json!({"method":"session/request_permission","id":3,"params":{}}),
            message("new"),
            message(" reply"),
            json!({"id":3,"result":{"stopReason":"end_turn"}}),
        ]
        .iter()
        .map(|v| format!("{v}\n"))
        .collect::<String>();
        let mut out = Vec::new();
        let turn = converse(input.as_bytes(), &mut out, Path::new("/test"), "hello", Some(&sid))?;
        assert_eq!(turn.thread_id, sid);
        assert_eq!(turn.reply, "new reply");
        let sent = String::from_utf8(out)?;
        assert!(sent.contains("session/load") && sent.contains("cancelled"));
        Ok(())
    }

    #[test]
    fn refusal_reports_only_denied_operations_from_this_prompt() -> Result<()> {
        let sid = uuid::Uuid::new_v4().to_string();
        let permission = |id: u32, command: &str| {
            json!({
                "method": "session/request_permission", "id": id,
                "params": {"sessionId":sid, "toolCall":{"kind":"execute", "rawInput":{"command":command}}}
            })
        };
        let input = [
            json!({"id":1,"result":{}}),
            permission(10, "git log"),
            json!({"id":2,"result":{"modes":{"currentModeId":AGENT}}}),
            permission(11, "git -C gs ls-remote --heads origin"),
            permission(12, "git -C gs status --short --branch"),
            permission(13, "git status private-filename"),
            json!({"id":3,"result":{"stopReason":"refusal"}}),
        ]
        .iter()
        .map(|v| format!("{v}\n"))
        .collect::<String>();
        let mut out = Vec::new();
        let err = converse(input.as_bytes(), &mut out, Path::new("/test"), "hello", Some(&sid))
            .unwrap_err()
            .to_string();
        assert!(err.contains("git ls-remote、git status"));
        assert_eq!(err.matches("git status").count(), 1);
        assert!(!err.contains("git log") && !err.contains("private-filename") && !err.contains("origin"));
        assert_eq!(String::from_utf8(out)?.matches("cancelled").count(), 4);
        Ok(())
    }

    #[test]
    fn refusal_without_permission_event_is_not_blamed_on_permissions() {
        let err = check_stop(&json!("refusal"), &[]).unwrap_err().to_string();
        assert!(err.contains("Kiro 拒绝") && err.contains("未拦截"));
        assert!(check_stop(&json!("end_turn"), &["git status"]).is_ok());
    }

    #[test]
    #[ignore = "需要登录 Kiro，使用临时 Git 仓库测试原生查询和续聊"]
    fn kiro_live_branch_and_resume() -> Result<()> {
        let tmp = tempfile::tempdir()?;
        let branch = format!("check-{}", uuid::Uuid::new_v4().simple());
        ensure!(
            std::process::Command::new("git")
                .current_dir(tmp.path())
                .args(["init", "-q", "-b", &branch, "gs"])
                .status()?
                .success(),
            "无法创建临时仓库"
        );
        let exec = Executor::new();
        let cfg = Config::default();
        let run = |text: &str, tid: Option<&str>| {
            exec.run_turn(
                "kiro-smoke",
                &cfg,
                "kiro",
                text,
                tmp.path(),
                "read-only",
                tid,
                Duration::from_secs(80),
            )
        };
        let first = run(
            "测试，请只用 shell 执行 git -C gs branch --show-current 并逐字返回完整分支名，别做其他操作。",
            None,
        )?;
        ensure!(first.reply.contains(&branch), "查询结果未匹配，{first:?}");
        let next = run(
            "请复述上一条中得到的完整分支名，不调用任何工具。",
            Some(&first.thread_id),
        )?;
        ensure!(
            next.thread_id == first.thread_id && next.reply.contains(&branch),
            "续聊未匹配，{next:?}"
        );
        ensure!(!tmp.path().join(".kiro").exists(), "不应修改工作区");
        Ok(())
    }
}
