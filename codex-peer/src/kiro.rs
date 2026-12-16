//! Kiro CLI 的 ACP 会话。每轮独立启动，权限取本次请求，不沿用上次的可写设置。
use anyhow::{ensure, Context, Result};
use serde_json::json;
use std::path::Path;

pub const AGENT: &str = "codex-peer-workspace";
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
pub fn profile(cwd: &Path, sandbox: &str, interactive: bool) -> Result<tempfile::TempDir> {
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
    if interactive {
        agent["prompt"] = json!("只在当前工作目录内操作。可以使用组合命令和管道，完整提交给执行方审批，遵守本轮读写限制。查询分支用 git branch --show-current，最近提交的短哈希和标题用 git log -1 --oneline，查看提交用 git show --stat HEAD 或 git show HEAD。禁止删除操作，不要绕过拒绝。没有授权时只返回已核实的结果。");
    }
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

#[cfg(test)]
mod tests {
    use super::*;
    use serde_json::Value;
    use crate::approval::acp::{check_stop, converse};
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
            let tmp = profile(workspace.path(), mode, false)?;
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
        let turn = converse(input.as_bytes(), &mut out, Path::new("/test"), "hello", Some(&sid), None, None)?;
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
        let err = converse(input.as_bytes(), &mut out, Path::new("/test"), "hello", Some(&sid), None, None)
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
        let err = check_stop("Kiro", &json!("refusal"), &[]).unwrap_err().to_string();
        assert!(err.contains("Kiro 拒绝") && err.contains("未拦截"));
        assert!(check_stop("Kiro", &json!("end_turn"), &["git status"]).is_ok());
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
                None,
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
