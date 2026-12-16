//! MCP stdio server used by the local Codex (`codex-peer mcp`).
//! Exposes tools to talk to peers' Codex. Newline-delimited JSON-RPC 2.0.

use crate::client::{self, AskArgs};
use crate::config::{db_path, Config};
use crate::store::Store;
use anyhow::{anyhow, Result};
use serde_json::{json, Value};
use std::collections::HashMap;
use std::io::{BufRead, Write};
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::{Arc, Mutex};
use std::time::Duration;

struct InFlight {
    peer: String,
    task_id: Option<String>,
    cancelled: Arc<AtomicBool>,
}

type InFlightMap = Arc<Mutex<HashMap<String, InFlight>>>;

fn tools() -> Value {
    json!([
        {
            "name": "list_peers",
            "description": "列出可以对话的同事 AI 助手、同事自填的职位、在线状态及其支持的后端（codex / claude / antigravity / kiro / custom）。",
            "inputSchema": {"type": "object", "properties": {}}
        },
        {
            "name": "ask_peer",
            "description": "给同事电脑上的 AI 助手（Codex / Claude Code / 自定义 CLI）发消息，让它在对方机器上处理问题并返回回复。\
执行方 AI 根据本机技能和需求自行安排工作；可在消息中明确说“你自行决定”。普通续聊传 thread_id。独立执行期间只用 get_reply 查进度。只有收到业务问题且本人确认后才能用原 task_id、question_id、revision 和 message 回答。\
如果返回 status 为 queued/running/waiting_approval，说明任务还没完成，请用 get_reply 继续查询。",
            "inputSchema": {
                "type": "object",
                "properties": {
                    "peer": {"type": "string", "description": "同事名（来自 list_peers）"},
                    "message": {"type": "string", "description": "要发给对方 AI 的完整请求，要写清楚背景和期望结果"},
                    "thread_id": {"type": "string", "description": "可选，继续之前的会话"},
                    "task_id":{"type":"string","description":"仅在回答业务问题时传入原任务编号"},
                    "question_id":{"type":"string","description":"当前待确认问题编号"},
                    "revision":{"type":"integer","description":"本次问题随附的版本号"},
                    "cwd": {"type": "string", "description": "可选，对方机器上的工作目录（必须在对方允许的目录内）"},
                    "backend": {"type": "string", "description": "可选，仅当用户明确点名要对方使用特定后端（codex / claude / antigravity / kiro / custom）时填写；否则必须省略不传，以使用对方配置的默认后端"},
                    "write": {"type": "boolean", "description": "用户明确要求实际开发或修改文件时传 true，需对方授权。默认只读，“自行决定”本身不授予写权限"},
                    "wait_seconds": {"type": "integer", "description": "可选，最多等待多少秒，默认取配置 mcp_wait_sec"}
                },
                "required": ["peer", "message"]
            }
        },
        {
            "name": "get_reply",
            "description": "查询之前 ask_peer 发起的任务结果。",
            "inputSchema": {
                "type": "object",
                "properties": {
                    "peer": {"type": "string"},
                    "task_id": {"type": "string"},
                    "wait_seconds": {"type": "integer", "description": "可选，最多等待多少秒"}
                },
                "required": ["peer", "task_id"]
            }
        },
        {
            "name": "cancel_task",
            "description": "取消普通请求。已由执行方独立处理的任务只能由执行方停止。",
            "inputSchema": {
                "type": "object",
                "properties": {"peer": {"type": "string"}, "task_id": {"type": "string"}},
                "required": ["peer", "task_id"]
            }
        },
        {
            "name": "list_threads",
            "description": "列出我和同事之间的历史会话（thread_id），用于继续之前的对话。",
            "inputSchema": {
                "type": "object",
                "properties": {"peer": {"type": "string", "description": "可选，只看某个同事"}}
            }
        }
    ])
}

fn s<'a>(args: &'a Value, k: &str) -> Option<&'a str> {
    args.get(k).and_then(|v| v.as_str()).filter(|v| !v.is_empty())
}

fn req_s<'a>(args: &'a Value, k: &str) -> Result<&'a str> {
    s(args, k).ok_or_else(|| anyhow!("缺少参数 {k}"))
}

fn format_task(peer: &str, v: &Value) -> String {
    if let Some(progress)=v["progress"].as_str() {
        let mut text=format!("peer: {peer}\ntask_id: {}\nstatus: {}\n进度：{progress}",s(v,"task_id").unwrap_or(""),s(v,"status").unwrap_or(""));
        if let Some(q)=v.get("question").filter(|q|q.is_object()) {
            text+=&format!("\n待发起人确认：{}\n选项：{}\nquestion_id: {}\nrevision: {}\n请转达问题，等本人明确答复后再用 ask_peer 传入 peer、task_id、question_id、revision、message。不要代选。",s(q,"text").unwrap_or(""),q["options"],s(q,"id").unwrap_or(""),v["revision"]);
        } else if let Some(report)=s(v,"reply") {
            text+=&format!("\n交付结果：{report}");
        } else if v["status"]!="cancelled" && v["status"]!="error" {
            text+="\n执行方独立处理，使用 get_reply 查询原任务即可。";
        }
        return text;
    }
    let status = v["status"].as_str().unwrap_or("?");
    let backend = v["backend"].as_str().unwrap_or("codex");
    let mut out = format!(
        "peer: {peer}\nbackend: {backend}\nstatus: {status}\ntask_id: {}\nthread_id: {}\ncwd: {}\nsandbox: {}\n",
        v["task_id"].as_str().unwrap_or(""),
        v["thread_id"].as_str().unwrap_or("(会话创建中)"),
        v["cwd"].as_str().unwrap_or(""),
        v["sandbox"].as_str().unwrap_or(""),
    );
    match status {
        "done" => {
            if let Some(files) = v["files"].as_array().filter(|f| !f.is_empty()) {
                out += "changed_files:\n";
                for f in files {
                    out += &format!("  - {}\n", f.as_str().unwrap_or(""));
                }
            }
            out += &format!("\n----- {peer} ({backend}) 回复 -----\n{}", v["reply"].as_str().unwrap_or(""));
            out += "\n\n（如需继续这个对话，调用 ask_peer 时带上上面的 thread_id）";
        }
        "error" | "cancelled" => out += &format!("\nerror: {}", v["error"].as_str().unwrap_or("")),
        "waiting_approval" => out += "\n正在等待执行方本机审批。请用 get_reply 查询原任务，不要重复提交。",
        _ => out += "\n任务仍在执行，请稍后用 get_reply(peer, task_id) 查询结果。",
    }
    out
}

fn call_tool(name: &str, args: &Value, req_key: Option<&str>, inflight: &InFlightMap) -> Result<String> {
    let cfg = Config::load()?;
    let store = Store::open(&db_path()).ok();
    let wait_of = |args: &Value| Duration::from_secs(args.get("wait_seconds").and_then(|w| w.as_u64()).unwrap_or(cfg.mcp_wait_sec));
    match name {
        "list_peers" => {
            if cfg.peers.is_empty() {
                return Ok("还没有配置任何同事。请在 codex-peer 桌面程序里导入同事的邀请码。".into());
            }
            let mut out = String::new();
            for (n, p) in &cfg.peers {
                let mut position = None;
                let state = if p.outbound_token.is_empty() {
                    "未导入对方邀请码（不能调用）".to_string()
                } else {
                    match client::health(&cfg, n) {
                        Ok(v) => {
                            position = v.position;
                            format!("在线（默认: {}, 可用: {}）", v.default_backend, v.backends)
                        }
                        Err(e) => format!("离线/不可用: {e}"),
                    }
                };
                let title = cfg.peer_position(n, position.as_deref());
                let job = if title.is_empty() { String::new() } else { format!("  职位（自填）{title:?}") };
                out += &format!("- {n}: {state}  ({}){job}\n", p.url);
            }
            Ok(out)
        }
        "ask_peer" => {
            if std::env::var("CODEX_PEER_DEPTH").ok().as_deref() == Some("1") {
                return Err(anyhow!("当前会话本身由同事远程调用，禁止再次调用其他同事（防止循环）"));
            }
            let peer = req_s(args, "peer")?;
            let message = req_s(args, "message")?;
            if ["task_id","question_id","revision"].iter().any(|k|args.get(k).is_some()) {
                if ["thread_id","backend","cwd","write"].iter().any(|k|args.get(k).is_some()){
                    return Err(anyhow!("业务确认不能指定会话、工具、目录或权限"));
                }
                let st=store.as_ref().ok_or_else(||anyhow!("无法打开本地数据库"))?;
                let v=client::answer(&cfg,st,peer,req_s(args,"task_id")?,req_s(args,"question_id")?,
                    args["revision"].as_u64().ok_or_else(||anyhow!("缺少 revision"))?,message)?;
                return Ok(format_task(peer,&v));
            }
            let cancel_flag = Arc::new(AtomicBool::new(false));
            if let Some(k) = req_key {
                inflight.lock().unwrap().insert(
                    k.to_string(),
                    InFlight { peer: peer.to_string(), task_id: None, cancelled: cancel_flag.clone() },
                );
            }
            let res = client::ask_cancellable(
                &cfg,
                store.as_ref(),
                AskArgs {
                    peer,
                    message,
                    thread_id: s(args, "thread_id"),
                    cwd: s(args, "cwd"),
                    backend: s(args, "backend"),
                    write: args.get("write").and_then(|w| w.as_bool()).unwrap_or(false),
                    wait: wait_of(args),
                },
                Some(&cancel_flag),
                |tid| {
                    if let Some(k) = req_key {
                        if let Some(entry) = inflight.lock().unwrap().get_mut(k) {
                            entry.task_id = Some(tid.to_string());
                        }
                    }
                },
                None,
            );
            if let Some(k) = req_key {
                inflight.lock().unwrap().remove(k);
            }
            Ok(format_task(peer, &res?))
        }
        "get_reply" => {
            let peer = req_s(args, "peer")?;
            let task_id = req_s(args, "task_id")?;
            let cancel_flag = Arc::new(AtomicBool::new(false));
            if let Some(k) = req_key {
                inflight.lock().unwrap().insert(
                    k.to_string(),
                    InFlight {
                        peer: peer.to_string(),
                        // 取消查询仅停止本次等待，不影响执行方。
                        task_id: None,
                        cancelled: cancel_flag.clone(),
                    },
                );
            }
            let res = client::wait_task(&cfg, store.as_ref(), peer, task_id, false, wait_of(args), Some(&cancel_flag), None);
            if let Some(k) = req_key {
                inflight.lock().unwrap().remove(k);
            }
            Ok(format_task(peer, &res?))
        }
        "cancel_task" => {
            let peer = req_s(args, "peer")?;
            let v = client::cancel(&cfg, peer, req_s(args, "task_id")?)?;
            Ok(v.to_string())
        }
        "list_threads" => {
            let st = store.ok_or_else(|| anyhow!("无法打开本地数据库"))?;
            let list = st.list_outbound(s(args, "peer"), 30)?;
            if list.is_empty() {
                return Ok("暂无历史会话".into());
            }
            Ok(list
                .iter()
                .map(|t| format!("- {} thread_id={} 轮数={} 首条: {}", t.peer, t.thread_id, t.turns, t.first_message))
                .collect::<Vec<_>>()
                .join("\n"))
        }
        _ => Err(anyhow!("未知工具 {name}")),
    }
}

fn handle(msg: &Value, inflight: &InFlightMap) -> Option<Value> {
    let id = msg.get("id").cloned();
    let method = msg["method"].as_str().unwrap_or("");
    let result = match method {
        "notifications/cancelled" => {
            if let Some(rid) = msg.get("params").and_then(|p| p.get("requestId")) {
                let key = rid.to_string();
                let to_cancel = {
                    let map = inflight.lock().unwrap();
                    map.get(&key).map(|e| {
                        e.cancelled.store(true, Ordering::SeqCst);
                        (e.peer.clone(), e.task_id.clone())
                    })
                };
                if let Some((peer, Some(tid))) = to_cancel {
                    if let Ok(cfg) = Config::load() {
                        let _ = client::cancel(&cfg, &peer, &tid);
                    }
                }
            }
            return None;
        }
        "initialize" => {
            let pv = msg["params"]["protocolVersion"].as_str().unwrap_or("2025-06-18");
            json!({
                "protocolVersion": pv,
                "capabilities": {"tools": {"listChanged": false}},
                "serverInfo": {"name": "codex-peer", "version": crate::server::VERSION},
                "instructions": "用 ask_peer 把问题交给同事电脑上的 AI 助手处理；除非用户明确指定后端，否则不要传 backend 参数（留空使用对方默认后端）；普通续聊带 thread_id。各类需求统一用 ask_peer，执行方 AI 按本机技能决定处理流程。独立执行中只查进度，不参与审计和修改。需要业务确认时转交本人，不代选。"
            })
        }
        "ping" => json!({}),
        "tools/list" => json!({"tools": tools()}),
        "tools/call" => {
            let name = msg["params"]["name"].as_str().unwrap_or("");
            let args = msg["params"].get("arguments").cloned().unwrap_or(json!({}));
            let req_key = id.as_ref().map(|v| v.to_string());
            match call_tool(name, &args, req_key.as_deref(), inflight) {
                Ok(text) => json!({"content": [{"type": "text", "text": text}], "isError": false}),
                Err(e) => json!({"content": [{"type": "text", "text": format!("错误: {e}")}], "isError": true}),
            }
        }
        _ => {
            id.as_ref()?; // notification: no response
            return Some(json!({"jsonrpc": "2.0", "id": id, "error": {"code": -32601, "message": "method not found"}}));
        }
    };
    id.map(|id| json!({"jsonrpc": "2.0", "id": id, "result": result}))
}

pub fn run() -> Result<()> {
    let stdin = std::io::stdin();
    let out = Arc::new(Mutex::new(std::io::stdout()));
    let inflight: InFlightMap = Arc::new(Mutex::new(HashMap::new()));
    let mut handles = Vec::new();
    for line in stdin.lock().lines() {
        let line = line?;
        if line.trim().is_empty() {
            continue;
        }
        let Ok(msg) = serde_json::from_str::<Value>(&line) else { continue };
        // tool calls may block for minutes: handle each request on its own thread
        let out = out.clone();
        let inflight = inflight.clone();
        handles.push(std::thread::spawn(move || {
            if let Some(resp) = handle(&msg, &inflight) {
                let mut o = out.lock().unwrap();
                let _ = writeln!(o, "{resp}");
                let _ = o.flush();
            }
        }));
    }
    for h in handles {
        let _ = h.join();
    }
    Ok(())
}
