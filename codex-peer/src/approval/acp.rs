//! Kiro 和 Antigravity 共用的 ACP 会话及权限回包。
use super::*;
use crate::{executor::TurnResult, kiro::AGENT};
use anyhow::{bail, ensure, Context, Result};
use serde_json::json;
use std::io::{BufRead, Write};

// ACP 只选本次允许或本次拒绝，不替用户保存后端的长期规则。
fn respond(turn: Option<&Arc<Turn>>, params: &Value) -> (Value, bool) {
    let option = |kind: &str| {
        params["options"].as_array()?.iter().find(|o| o["kind"] == kind)?["optionId"]
            .as_str()
            .filter(|s| !s.is_empty())
    };
    let accepted = turn.is_some_and(|turn| {
        let call = &params["toolCall"];
        let Some(op) = operation(turn, call) else {
            let label = permission_label(call);
            let reason = match call["kind"].as_str() {
                Some("execute") if command_text(call).is_none() => "缺少可核对的命令，已拦截",
                Some("execute") => "命令为空或包含控制字符，已拦截",
                Some("read" | "search" | "edit" | "delete" | "move") => "缺少完整的操作路径，已拦截",
                Some("fetch") => "缺少可核对的 HTTP 地址，已拦截",
                _ => "不支持此 ACP 工具，已拦截",
            };
            turn.audit(label, reason);
            if turn.interactive() && turn.cfg.read().unwrap().desktop_notify {
                crate::executor::send_notification("Codex Peer · 未进入审批", &format!("{label} · {reason}"));
            }
            return false;
        };
        if !op.kinds.contains(&Kind::Delete) && option("allow_once").is_none() {
            turn.audit(&op.label(), "未提供单次授权");
            return false;
        }
        let mut ticket = turn.ask(op, params["toolCall"]["title"].as_str().unwrap_or_default());
        loop {
            if let Some(ok) = ticket.poll() {
                break ok;
            }
            std::thread::sleep(Duration::from_millis(50));
        }
    });
    let selected = if turn.is_some_and(|t| t.interactive()) {
        option(if accepted { "allow_once" } else { "reject_once" })
    } else {
        None
    };
    let outcome = match selected {
        Some(id) => json!({"outcome":"selected","optionId":id}),
        None => json!({"outcome":"cancelled"}),
    };
    (json!({"outcome":outcome}), accepted && selected.is_some())
}

fn command_text(call: &Value) -> Option<&str> {
    let raw = &call["rawInput"];
    raw["command"].as_str().or_else(|| raw["CommandLine"].as_str())
}

fn operation(turn: &Turn, call: &Value) -> Option<Operation> {
    let raw = &call["rawInput"];
    let kind = call["kind"].as_str()?;
    let detail = json!({"kind":kind,"input":raw,"locations":call["locations"],"content":call["content"]});
    if kind == "execute" {
        let cwd = raw["cwd"]
            .as_str()
            .or(raw["working_dir"].as_str())
            .or(raw["working_directory"].as_str())
            .or(raw["Cwd"].as_str())
            .unwrap_or(&turn.task.cwd);
        return command(command_text(call)?, cwd, detail);
    }
    let mut op = Operation::new(
        match kind {
            "read" | "search" => Kind::Read,
            "delete" => return Some(Operation::new(Kind::Delete, detail)),
            "edit" | "move" => Kind::Write,
            // ACP fetch 仅展示有明确 URL 的网络请求。
            "fetch"
                if raw["url"]
                    .as_str()
                    .or_else(|| raw["Url"].as_str())
                    .or_else(|| raw["URL"].as_str())
                    .is_some_and(|u| u.starts_with("https://") || u.starts_with("http://")) =>
            {
                Kind::Network
            }
            _ => return None,
        },
        detail,
    );
    if op.kinds == [Kind::Network] {
        return Some(op);
    }
    for k in [
        "path",
        "file_path",
        "TargetFile",
        "AbsolutePath",
        "DirectoryPath",
        "SearchPath",
        "source",
        "destination",
        "new_path",
        "target",
        "directory",
    ] {
        if let Some(path) = raw[k].as_str() {
            op.paths.push(path.into());
        }
    }
    if let Some(content) = call["content"].as_array() {
        for item in content.iter().filter(|i| i["type"] == "diff") {
            if item.get("newText").is_some_and(Value::is_null) && item["oldText"].is_string() {
                return Some(Operation::new(Kind::Delete, op.detail));
            }
            op.paths.push(item["path"].as_str()?.into());
        }
    }
    if let Some(locations) = call["locations"].as_array() {
        for loc in locations {
            op.paths.push(loc["path"].as_str()?.into());
        }
    }
    op.paths.sort();
    op.paths.dedup();
    (op.paths.len() >= if kind == "move" { 2 } else { 1 }).then_some(op)
}

fn send(out: &mut impl Write, msg: Value) -> Result<()> {
    writeln!(out, "{msg}")?;
    out.flush()?;
    Ok(())
}

// 错误会回传给发起方，只记录操作类型，不转发命令参数、路径或工具输出。
fn permission_label(call: &Value) -> &'static str {
    let command = command_text(call).or_else(|| call["title"].as_str());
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
        Some("fetch") => "网络访问",
        _ => "工具调用",
    }
}

pub(crate) fn check_stop(name: &str, reason: &Value, denied: &[&str]) -> Result<()> {
    match reason.as_str() {
        Some("end_turn") => Ok(()),
        Some("refusal" | "cancelled") if !denied.is_empty() => bail!(
            "{name} 本轮中断。接收端的工具权限未允许以下操作：{}。文件写入和命令执行权限分别控制。",
            denied.join("、")
        ),
        Some("refusal") => bail!("{name} 拒绝了本轮请求（refusal），本轮未拦截工具授权请求。"),
        Some("cancelled") => bail!("{name} 取消了本轮请求"),
        Some("max_tokens") => bail!("{name} 回复达到长度上限，请缩小问题范围"),
        Some("max_turn_requests") => bail!("{name} 本轮达到请求次数上限，请拆分任务"),
        _ => bail!("{name} 回复中断，未识别的结束原因"),
    }
}

pub struct Agy {
    pub mode: &'static str,
    pub options: Vec<(&'static str, String)>,
}
impl Agy {
    pub fn build(cfg: &Config, sandbox: &str) -> Result<(Self, Vec<String>)> {
        let mode = if sandbox == "workspace-write" {
            "default"
        } else {
            "plan"
        };
        let mut options = vec![];
        let mut flags = vec![
            "acp".into(),
            "--stdio".into(),
            "--include-default-customizations=false".into(),
        ];
        let mut args = cfg.agy_extra_args.iter();
        while let Some(arg) = args.next() {
            let (flag, value) = arg.split_once('=').map_or((arg.as_str(), None), |(k, v)| (k, Some(v)));
            if flag == "--sandbox" && value.is_none() {
                flags.push(arg.clone());
                continue;
            }
            let key = match flag {
                "--model" => "model",
                "--effort" => "thought_level",
                "--agent" => "--agent",
                _ => bail!("Antigravity 交互审批仅支持 --model、--effort、--agent 和 --sandbox"),
            };
            let v = value
                .or_else(|| args.next().map(String::as_str))
                .filter(|s| !s.is_empty() && !s.starts_with('-'))
                .context("Antigravity 参数缺少值")?;
            if key == "--agent" {
                flags.extend([key.into(), v.into()])
            } else {
                options.push((key, v.into()))
            }
        }
        Ok((Self { mode, options }, flags))
    }
}

pub fn converse(
    mut input: impl BufRead,
    mut out: impl Write,
    cwd: &Path,
    prompt: &str,
    thread: Option<&str>,
    turn_approval: Option<&Arc<Turn>>,
    agy: Option<Agy>,
) -> Result<TurnResult> {
    let name = if agy.is_some() { "Antigravity" } else { "Kiro" };
    let mut turn = TurnResult::default();
    let mut denied = Vec::new();
    let mut tools = std::collections::HashMap::<String, Value>::new();
    let mut session = json!({"cwd":cwd,"mcpServers":[]});
    let method = if let Some(id) = thread {
        uuid::Uuid::parse_str(id).context("ACP 会话编号无效")?;
        session["sessionId"] = json!(id);
        "session/load"
    } else {
        "session/new"
    };
    let mut steps = vec![
        (1, "initialize", json!({"protocolVersion":1,"clientCapabilities":{}})),
        (2, method, session),
    ];
    if let Some(agy) = agy {
        for (key, value) in agy.options {
            steps.push((
                steps.len() + 2,
                "session/set_config_option",
                json!({"configId":key,"value":value}),
            ));
        }
        steps.push((steps.len() + 2, "session/set_mode", json!({"modeId":agy.mode})));
    }
    steps.push((3, "session/prompt", json!({"prompt":[{"type":"text","text":prompt}]})));
    for (id, method, params) in steps {
        let mut params = params;
        if id >= 3 {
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
                "{name} 会话连接中断，请检查登录状态及 CLI 版本"
            );
            let v: Value = serde_json::from_str(&line).context("无法解析 ACP 响应")?;
            if let Some(event) = v["method"].as_str() {
                if event == "session/request_permission" {
                    // 只归因于本次请求，忽略加载历史会话时的事件。
                    let mut params = v["params"].clone();
                    let current = id == 3 && params["sessionId"] == turn.thread_id && !v["id"].is_null();
                    // ACP 允许权限申请只带 toolCallId，按本轮已收到的更新还原操作。
                    if let Some(old) = params["toolCall"]["toolCallId"].as_str().and_then(|k| tools.get(k)) {
                        if let Some(call) = params["toolCall"].as_object_mut() {
                            for key in ["kind", "title", "rawInput", "locations", "content"] {
                                if !call.contains_key(key) && !old[key].is_null() {
                                    call.insert(key.into(), old[key].clone());
                                }
                            }
                        }
                    }
                    let (result, allowed) = respond(turn_approval.filter(|_| current), &params);
                    if current && !allowed {
                        let label = permission_label(&params["toolCall"]);
                        if !denied.contains(&label) {
                            denied.push(label);
                        }
                    }
                    send(&mut out, json!({"jsonrpc":"2.0","id":v["id"],"result":result}))?;
                } else if event == "session/update" && id == 3 && v["params"]["sessionId"] == turn.thread_id {
                    // session/load 会回放历史，此处只收本轮输出。
                    let update = &v["params"]["update"];
                    if let Some(key) = update["toolCallId"].as_str() {
                        if matches!(update["status"].as_str(), Some("completed" | "failed")) {
                            tools.remove(key);
                        } else if let Some(fields) = update.as_object() {
                            let tool = tools.entry(key.to_owned()).or_insert_with(|| json!({}));
                            for (k, v) in fields {
                                tool[k] = v.clone();
                            }
                        }
                    }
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
                    "{name} {method} 失败：{}",
                    err["message"].as_str().unwrap_or("请检查登录与会话状态")
                );
            }
            let result = &v["result"];
            if id == 2 {
                ensure!(
                    name != "Kiro" || result["modes"]["currentModeId"] == AGENT,
                    "未加载 Kiro 专用权限配置，已停止请求"
                );
                let sid = thread
                    .or_else(|| result["sessionId"].as_str())
                    .context("ACP 未返回会话编号")?;
                uuid::Uuid::parse_str(sid).context("ACP 会话编号无效")?;
                turn.thread_id = sid.into();
            } else if id == 3 {
                check_stop(name, &result["stopReason"], &denied)?;
            }
            break;
        }
    }
    turn.reply = turn.reply.trim().to_string();
    ensure!(!turn.reply.is_empty(), "{name} 未返回文本回复");
    Ok(turn)
}
