//! Outbound client: talks to a peer's codex-peer service.

use crate::config::Config;
use base64::{engine::general_purpose::URL_SAFE_NO_PAD, Engine as _};
use crate::store::Store;
use anyhow::{anyhow, bail, Result};
use serde_json::{json, Value};
use std::sync::atomic::{AtomicBool, Ordering};
use std::time::{Duration, Instant};

fn agent() -> ureq::Agent {
    ureq::AgentBuilder::new()
        .timeout_connect(Duration::from_secs(5))
        .timeout(Duration::from_secs(30))
        .build()
}

fn depth() -> String {
    std::env::var("CODEX_PEER_DEPTH").unwrap_or_else(|_| "0".into())
}

fn call(cfg: &Config, peer: &str, method: &str, path: &str, body: Option<Value>) -> Result<Value> {
    let p = cfg.peers.get(peer).ok_or_else(|| anyhow!("未配置同事「{peer}」"))?;
    if p.url.is_empty() || p.outbound_token.is_empty() {
        bail!("还没有导入同事「{peer}」的邀请码，无法调用对方");
    }
    let url = format!("{}{}", p.url.trim_end_matches('/'), path);
    let req = agent()
        .request(method, &url)
        .set("X-Codex-Peer", &crate::config::encode_peer_name(&cfg.name)?)
        .set("Authorization", &format!("Bearer {}", p.outbound_token))
        .set("X-Codex-Peer-Depth", &depth());
    let resp = match body {
        Some(b) => req.send_json(b),
        None => req.call(),
    };
    match resp {
        Ok(r) => Ok(r.into_json()?),
        Err(ureq::Error::Status(code, r)) => {
            let v: Value = r.into_json().unwrap_or(json!({}));
            bail!("同事「{peer}」返回 {code}: {}", v["error"].as_str().unwrap_or("未知错误"))
        }
        Err(e) => bail!("连接同事「{peer}」失败（{url}）: {e}"),
    }
}

/// 个人邀请码只能提交连接申请，不作为普通请求的凭据。
pub fn request_pairing(cfg: &Config, peer: &str, invite: &str) -> Result<String> {
    let target = cfg.peers.get(peer).ok_or_else(|| anyhow!("同事不存在"))?;
    let hash = crate::config::sha256_hex(&target.outbound_token);
    let response = ureq::AgentBuilder::new()
        .redirects(0)
        .timeout(Duration::from_secs(10))
        .build()
        .post(&format!("{}/v1/pair", target.url))
        .set("X-Codex-Peer", &crate::config::encode_peer_name(&cfg.name)?)
        .set("Authorization", &format!("Bearer {invite}"))
        .set("X-Codex-Peer-Depth", &depth())
        .set("X-Codex-Peer-Key-Hash", &hash)
        .set("X-Codex-Peer-Position", &URL_SAFE_NO_PAD.encode(&cfg.position))
        .call();
    let result: Value = match response {
        Ok(r) => r.into_json()?,
        Err(ureq::Error::Status(_, r)) => {
            let v: Value = r.into_json().unwrap_or_default();
            bail!("{}", v["error"].as_str().unwrap_or("请确认对方已启动接收服务并使用个人邀请码"));
        }
        Err(_) => bail!("无法连接 {peer}，请核对地址及服务状态后重新导入"),
    };
    match result["approved"].as_bool() {
        Some(true) => Ok(format!("{peer} 已确认连接")),
        Some(false) => Ok(format!("等待 {peer} 确认 · 请核对确认码 {}，通过后刷新状态", &hash[..12])),
        None => bail!("对方返回的申请状态无效"),
    }
}

#[derive(Clone)]
pub struct PeerHealth {
    pub position: Option<String>,
    pub default_backend: String,
    pub backends: String,
}

pub fn health(cfg: &Config, peer: &str) -> Result<PeerHealth> {
    let v = call(cfg, peer, "GET", "/v1/health", None)?;
    let position = v["position"].as_str().and_then(|s| crate::config::normalize_position(s).ok());
    let default_backend = v["default_backend"].as_str().unwrap_or("codex").to_owned();
    let backends = v["backends"]
        .as_array()
        .map(|a| a.iter().filter_map(|x| x.as_str()).collect::<Vec<_>>().join(", "))
        .unwrap_or_else(|| default_backend.clone());
    Ok(PeerHealth { position, default_backend, backends })
}

pub fn get_task(cfg: &Config, peer: &str, task_id: &str) -> Result<Value> {
    let task_id = uuid::Uuid::parse_str(task_id)?;
    call(cfg, peer, "GET", &format!("/v1/tasks/{task_id}"), None)
}

pub fn answer(cfg:&Config, store:&Store, peer:&str, id:&str, question:&str, revision:u64, text:&str)->Result<Value>{
    let id=uuid::Uuid::parse_str(id)?;
    let response=call(cfg,peer,"POST",&format!("/v1/tasks/{id}/answer"),
        Some(json!({"question_id":question,"revision":revision,"answer":text})))?;
    store.remember_progress(peer,&response)?;
    Ok(response)
}

pub fn cancel(cfg: &Config, peer: &str, task_id: &str) -> Result<Value> {
    let task_id = uuid::Uuid::parse_str(task_id)?;
    call(cfg, peer, "POST", &format!("/v1/tasks/{task_id}/cancel"), None)
}

pub fn finished(v: &Value) -> bool {
    matches!(v["status"].as_str(), Some("done" | "error" | "cancelled"))
}

/// Poll a task until it finishes, `wait` elapses, or `cancel_flag` is set.
pub fn wait_task(
    cfg: &Config,
    store: Option<&Store>,
    peer: &str,
    task_id: &str,
    initial_mcp_call: bool,
    wait: Duration,
    cancel_flag: Option<&AtomicBool>,
    approval: Option<&AtomicBool>,
) -> Result<Value> {
    let mut elapsed = Duration::ZERO;
    let mut last = Instant::now();
    let mut waiting = false;
    loop {
        if cancel_flag.is_some_and(|f| f.load(Ordering::SeqCst)) {
            if !initial_mcp_call { bail!("已停止查询"); }
            let _ = cancel(cfg, peer, task_id);
            bail!("调用端已取消，已通知对方停止任务 {task_id}");
        }
        let v = get_task(cfg, peer, task_id)?;
        if v["progress"].is_string() {
            if let Some(store)=store {store.remember_progress(peer,&v)?;}
            return Ok(v);
        }
        if !waiting || cancel_flag.is_some() {
            elapsed += last.elapsed();
        }
        last = Instant::now();
        waiting = v["status"] == "waiting_approval";
        if let Some(state) = approval {
            state.store(waiting, Ordering::SeqCst);
        } else if waiting && initial_mcp_call {
            // MCP 首次发起时尽快返回任务 ID。桌面和命令行继续等待原任务。
            if let Some(s)=store {let _=s.follow_pending(peer,task_id);}
            return Ok(v);
        }
        if finished(&v) {
            if let Some(s)=store {let _=s.stop_pending(peer,task_id);}
            if let (Some(s), Some(tid), Some("done")) = (store, v["thread_id"].as_str(), v["status"].as_str()) {
                let _ = s.record_outbound(peer, task_id, tid);
            }
            return Ok(v);
        }
        if elapsed >= wait {
            if let Some(s)=store {let _=s.follow_pending(peer,task_id);}
            return Ok(v);
        }
        for _ in 0..7 {
            if cancel_flag.is_some_and(|f| f.load(Ordering::SeqCst)) {
                if !initial_mcp_call { bail!("已停止查询"); }
                let _ = cancel(cfg, peer, task_id);
                bail!("调用端已取消，已通知对方停止任务 {task_id}");
            }
            std::thread::sleep(Duration::from_millis(200));
        }
    }
}

pub struct AskArgs<'a> {
    pub peer: &'a str,
    pub message: &'a str,
    pub thread_id: Option<&'a str>,
    pub cwd: Option<&'a str>,
    pub backend: Option<&'a str>,
    pub write: bool,
    pub wait: Duration,
}

pub fn ask(cfg: &Config, store: Option<&Store>, a: AskArgs) -> Result<Value> {
    ask_cancellable(cfg, store, a, None, |_| {}, None)
}

pub fn ask_cancellable<F: FnOnce(&str)>(
    cfg: &Config,
    store: Option<&Store>,
    a: AskArgs,
    cancel_flag: Option<&AtomicBool>,
    on_task_id: F,
    approval: Option<&AtomicBool>,
) -> Result<Value> {
    if cancel_flag.is_some_and(|f| f.load(Ordering::SeqCst)) {
        bail!("调用端已取消");
    }
    let body = json!({
        "message": a.message,
        "thread_id": a.thread_id.filter(|t| !t.is_empty()),
        "cwd": a.cwd.filter(|c| !c.is_empty()),
        "backend": a.backend.filter(|b| !b.is_empty()),
        "write": a.write,
    });
    let v = call(cfg, a.peer, "POST", "/v1/ask", Some(body))?;
    let task_id = v["task_id"].as_str().ok_or_else(|| anyhow!("对方返回缺少 task_id"))?.to_string();
    if let Some(s) = store { let _ = s.track_outbound(a.peer, &task_id, a.message); }
    on_task_id(&task_id);
    if cancel_flag.is_some_and(|f| f.load(Ordering::SeqCst)) {
        let _ = cancel(cfg, a.peer, &task_id);
        bail!("调用端已取消，已通知对方停止任务 {task_id}");
    }
    if a.wait.is_zero() {
        if let Some(s)=store {let _=s.follow_pending(a.peer,&task_id);}
        return Ok(v);
    }
    wait_task(cfg, store, a.peer, &task_id, cancel_flag.is_some(), a.wait, cancel_flag, approval)
}
