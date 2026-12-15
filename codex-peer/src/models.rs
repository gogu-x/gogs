//! 模型只在用户打开下拉框时查询，选择结果与设置页共用同一组 CLI 参数。
use crate::{config::Config, executor::Executor, installer::Tool};
use anyhow::{ensure, Context, Result};
use serde_json::Value;
use std::{
    io::{Read, Write},
    process::{Command, Stdio},
    time::{Duration, Instant},
};

#[derive(Debug, Clone)]
pub struct Model {
    pub id: String,
    pub name: String,
}

impl Tool {
    pub fn args(self, cfg: &Config) -> &[String] {
        match self {
            Self::Codex => &cfg.codex_extra_args,
            Self::Claude => &cfg.claude_extra_args,
            Self::Agy => &cfg.agy_extra_args,
            Self::Kiro => &cfg.kiro_extra_args,
        }
    }

    pub fn set_args(self, cfg: &mut Config, args: Vec<String>) {
        match self {
            Self::Codex => cfg.codex_extra_args = args,
            Self::Claude => cfg.claude_extra_args = args,
            Self::Agy => cfg.agy_extra_args = args,
            Self::Kiro => cfg.kiro_extra_args = args,
        }
    }

    // Codex 的 -m 是会话参数，不能直接传给 app-server 进程。
    pub fn split_model<'a>(self, args: &'a [String]) -> (Option<&'a str>, Vec<String>) {
        let mut model = None;
        let mut rest = vec![];
        let mut iter = args.iter().peekable();
        while let Some(arg) = iter.next() {
            if arg == "--model" || (self == Tool::Codex && arg == "-m") {
                if iter.peek().is_some_and(|a| !a.starts_with('-')) {
                    model = iter.next().map(String::as_str);
                }
            } else if let Some(id) = arg.strip_prefix("--model=") {
                model = Some(id);
            } else {
                rest.push(arg.clone());
            }
        }
        (model.filter(|s| !s.is_empty()), rest)
    }

    pub fn with_model(self, args: &[String], id: &str) -> Vec<String> {
        let (_, mut rest) = self.split_model(args);
        if !id.is_empty() {
            rest.extend(["--model".to_owned(), id.to_owned()]);
        }
        rest
    }

    pub fn models(self, path: &str, cfg: &Config, exec: &Executor) -> Result<Vec<Model>> {
        let mut list = vec![];
        match self {
            Self::Codex => {
                for item in exec.codex_models(cfg)? {
                    push(
                        &mut list,
                        item["model"].as_str().or_else(|| item["id"].as_str()),
                        item["displayName"].as_str(),
                    );
                }
            }
            Self::Claude => {
                // 只请求 SDK 初始化元数据，不发送用户消息，不加载 MCP 工具。
                let out = probe(
                    path,
                    &[
                        "-p",
                        "--verbose",
                        "--input-format",
                        "stream-json",
                        "--output-format",
                        "stream-json",
                        "--strict-mcp-config",
                        "--tools",
                        "",
                        "--no-session-persistence",
                    ],
                    Some(r#"{"type":"control_request","request_id":"peer-models","request":{"subtype":"initialize"}}"#),
                )?;
                for v in out.lines().filter_map(|l| serde_json::from_str::<Value>(l).ok()) {
                    if v["type"] != "control_response" || v["response"]["request_id"] != "peer-models" {
                        continue;
                    }
                    for m in v["response"]["response"]["models"].as_array().into_iter().flatten() {
                        if m["value"] != "default" {
                            push(&mut list, m["value"].as_str(), m["displayName"].as_str());
                        }
                    }
                }
            }
            Self::Kiro => {
                let out = probe(path, &["chat", "--list-models", "--format", "json"], None)?;
                let v: Value = serde_json::from_str(&out)?;
                for m in v["models"].as_array().into_iter().flatten() {
                    push(
                        &mut list,
                        m["model_id"].as_str().or_else(|| m["model_name"].as_str()),
                        m["model_name"].as_str(),
                    );
                }
            }
            Self::Agy => {
                for line in probe(path, &["models"], None)?.lines() {
                    if let Some((id, name)) = line.split_once('\t') {
                        push(&mut list, Some(id), Some(name));
                    }
                }
            }
        }
        ensure!(!list.is_empty(), "没有读取到模型，请检查 CLI 版本和登录状态");
        Ok(list)
    }
}

fn push(list: &mut Vec<Model>, id: Option<&str>, name: Option<&str>) {
    let Some(id) = id.map(str::trim) else { return };
    if id.is_empty()
        || id.starts_with('-')
        || id.chars().any(|c| c.is_whitespace() || c.is_control())
        || list.iter().any(|m| m.id == id)
    {
        return;
    }
    let name = name.map(str::trim).filter(|s| !s.is_empty()).unwrap_or(id);
    list.push(Model {
        id: id.into(),
        name: name.into(),
    });
}

fn probe(path: &str, args: &[&str], input: Option<&str>) -> Result<String> {
    let dir = tempfile::tempdir()?;
    let mut cmd = Command::new(path);
    cmd.args(args)
        .current_dir(dir.path())
        .env("CODEX_PEER_DEPTH", "1")
        .env("NO_COLOR", "1")
        .stdin(Stdio::piped())
        .stdout(Stdio::piped())
        .stderr(Stdio::null());
    #[cfg(windows)]
    {
        use std::os::windows::process::CommandExt;
        cmd.creation_flags(0x0800_0000 | 0x0000_0200);
    }
    #[cfg(unix)]
    {
        use std::os::unix::process::CommandExt;
        cmd.process_group(0);
    }
    let mut child = cmd.spawn().context("无法启动模型查询")?;
    let mut stdin = child.stdin.take().unwrap();
    if let Some(line) = input {
        let _ = writeln!(stdin, "{line}");
    }
    drop(stdin);
    let stdout = child.stdout.take().unwrap();
    let (tx, rx) = std::sync::mpsc::channel();
    std::thread::spawn(move || {
        let mut text = String::new();
        let _ = tx.send(stdout.take(2 * 1024 * 1024).read_to_string(&mut text).map(|_| text));
    });
    let start = Instant::now();
    let timeout = Duration::from_secs(20);
    loop {
        if let Some(status) = child.try_wait()? {
            ensure!(status.success(), "模型查询失败，请检查 CLI 登录状态");
            return Ok(rx
                .recv_timeout(timeout.saturating_sub(start.elapsed()))
                .context("模型查询超时")??);
        }
        if start.elapsed() >= timeout {
            crate::executor::kill_tree(&mut child);
            let _ = child.wait();
            anyhow::bail!("模型查询超时，请重试");
        }
        std::thread::sleep(Duration::from_millis(80));
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::installer::TOOLS;

    #[test]
    fn selection_preserves_other_options_and_resets() {
        for tool in TOOLS {
            let args = vec!["--model".into(), "before".into(), "--effort".into(), "high".into()];
            let updated = tool.with_model(&args, "after");
            assert_eq!(updated, ["--effort", "high", "--model", "after"]);
            assert_eq!(tool.split_model(&updated).0, Some("after"));
            assert_eq!(tool.with_model(&updated, ""), ["--effort", "high"]);
        }
        assert_eq!(
            Tool::Codex.with_model(&["-m".into(), "old".into(), "--model=other".into()], "new"),
            ["--model", "new"]
        );
    }

    #[test]
    #[ignore = "只读取本机已安装工具的模型列表"]
    fn list_local_models() -> Result<()> {
        let exec = Executor::new();
        let cfg = Config::default();
        for tool in TOOLS {
            let path = crate::executor::resolve_bin(tool.command(), tool.command())?;
            let list = tool.models(&path.to_string_lossy(), &cfg, &exec);
            eprintln!("{tool:?} {:?}", list.as_ref().map(|v| v.len()));
            assert!(!list?.is_empty());
        }
        exec.shutdown();
        Ok(())
    }
}
