//! Claude Code 的双向 stream-json。只答复当前工具请求，不修改后端权限规则。
use super::*;
use crate::executor::{parse_claude_json, TurnResult};
use anyhow::{bail, ensure, Result};
use serde_json::json;
use std::io::{BufRead, Write};

fn operation(t: &Turn, req: &Value) -> Option<Operation> {
    let input = &req["input"];
    let tool = req["tool_name"].as_str()?;
    let detail = json!({"tool":tool,"input":input});
    let kind = match tool {
        "Delete" | "DeleteFile" => return Some(Operation::new(Kind::Delete, detail)),
        "NotebookEdit" if input["edit_mode"] == "delete" => return Some(Operation::new(Kind::Delete, detail)),
        "Bash" => {
            let mut op = command(input["command"].as_str()?, &t.task.cwd, detail)?;
            if input["run_in_background"] == true {
                if let Some(preview) = op.command_preview.as_mut() {
                    preview.insert_str(0, "后台运行 · ");
                }
            }
            return Some(op);
        }
        "Read" | "Grep" | "Glob" => Kind::Read,
        "Write" | "Edit" | "MultiEdit" | "NotebookEdit" => Kind::Write,
        "WebFetch" | "WebSearch" => Kind::Network,
        _ => return None,
    };
    let mut op = Operation::new(kind, detail);
    if kind != Kind::Network {
        let path = input["file_path"]
            .as_str()
            .or(input["notebook_path"].as_str())
            .or(input["path"].as_str())
            .or_else(|| matches!(tool, "Glob" | "Grep").then_some(t.task.cwd.as_str()))?;
        op.paths.push(path.into());
    }
    Some(op)
}

fn authorize(t: &Arc<Turn>, req: &Value) -> Value {
    if let Some(op) = operation(t, req) {
        let mut ticket = t.ask(op, req["input"]["description"].as_str().unwrap_or_default());
        loop {
            match ticket.poll() {
                None => std::thread::sleep(Duration::from_millis(50)),
                Some(false) => break,
                Some(true) => return json!({"behavior":"allow","updatedInput":req["input"]}),
            }
        }
    } else {
        t.audit("Claude 工具", "操作不支持或超出权限");
    }
    json!({"behavior":"deny","message":"执行方未授权本次工具调用"})
}

pub fn converse(input: impl BufRead, mut out: impl Write, prompt: &str, t: &Arc<Turn>) -> Result<TurnResult> {
    let init = json!({"type":"control_request","request_id":"peer-init","request":{"subtype":"initialize"}});
    writeln!(out, "{init}")?;
    out.flush()?;
    let mut started = false;
    for line in input.lines() {
        let line = line?;
        if line.trim().is_empty() {
            continue;
        }
        let msg: Value = serde_json::from_str(&line)?;
        match msg["type"].as_str() {
            Some("control_response") if !started && msg["response"]["request_id"] == "peer-init" => {
                ensure!(msg["response"]["subtype"] == "success", "Claude Code 初始化失败");
                let user = json!({"type":"user","message":{"role":"user","content":prompt},"parent_tool_use_id":null,"session_id":""});
                writeln!(out, "{user}")?;
                out.flush()?;
                started = true;
            }
            Some("control_request") => {
                let id = &msg["request_id"];
                let req = &msg["request"];
                let reply = if started && id.is_string() && req["subtype"] == "can_use_tool" {
                    json!({"subtype":"success","request_id":id,"response":authorize(t,req)})
                } else {
                    json!({"subtype":"error","request_id":id,"error":"Unsupported control request"})
                };
                writeln!(out, "{}", json!({"type":"control_response","response":reply}))?;
                out.flush()?;
            }
            Some("result") if started => {
                let result = parse_claude_json(&line)?;
                ensure!(!result.thread_id.is_empty(), "Claude Code 未返回会话编号");
                return Ok(result);
            }
            _ => {}
        }
    }
    bail!("Claude Code 双向会话中断，请检查 CLI 版本与登录状态")
}
