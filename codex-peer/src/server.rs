//! Inbound HTTP service (receives requests from peers).
//!
//! Endpoints (all require headers `X-Codex-Peer: <name>` and `Authorization: Bearer <token>`):
//!   POST /v1/pair                 只提交申请，使用个人邀请码
//!   GET  /v1/health
//!   POST /v1/ask                  {message, thread_id?, cwd?, write?}
//!   GET  /v1/tasks/{id}
//!   POST /v1/tasks/{id}/cancel
//!   POST /v1/tasks/{id}/answer   {question_id, revision, answer}

use crate::config::{ct_eq, sha256_hex};
use base64::{engine::general_purpose::URL_SAFE_NO_PAD, Engine as _};
use crate::engine::{ApiError, AskRequest, Engine};
use anyhow::{anyhow, Result};
use serde_json::{json, Value};
use std::io::Read;
use std::sync::Arc;
use tiny_http::{Header, Method, Request, Response, Server};

pub const VERSION: &str = env!("CARGO_PKG_VERSION");

pub struct ServerHandle {
    server: Arc<Server>,
    join: Option<std::thread::JoinHandle<()>>,
    pub addr: String,
}

impl ServerHandle {
    pub fn stop(mut self) {
        self.server.unblock();
        if let Some(j) = self.join.take() {
            let _ = j.join();
        }
    }
}

pub fn start(engine: Arc<Engine>, listen: &str) -> Result<ServerHandle> {
    let server = Arc::new(Server::http(listen).map_err(|e| {
        if e.downcast_ref::<std::io::Error>().is_some_and(|err| err.kind() == std::io::ErrorKind::AddrInUse) {
            anyhow!("{listen} 已被占用。若旧版 Codex Peer 仍在接收，请先关闭旧窗口。")
        } else {
            anyhow!("无法监听 {listen}: {e}")
        }
    })?);
    engine.on_listening();
    let s = server.clone();
    let join = std::thread::spawn(move || {
        for req in s.incoming_requests() {
            let e = engine.clone();
            std::thread::spawn(move || handle(e, req));
        }
    });
    Ok(ServerHandle { server, join: Some(join), addr: listen.to_string() })
}

fn header(req: &Request, name: &str) -> Option<String> {
    req.headers()
        .iter()
        .find(|h| h.field.as_str().as_str().eq_ignore_ascii_case(name))
        .map(|h| h.value.as_str().to_string())
}

fn peer_name(req: &Request) -> Result<String, ApiError> {
    header(req, "X-Codex-Peer")
        .and_then(|value| crate::config::decode_peer_name(&value))
        .ok_or_else(|| ApiError(400, "本机名无效或编码错误".into()))
}

fn respond(req: Request, status: u16, body: Value) {
    let ct = Header::from_bytes("Content-Type", "application/json; charset=utf-8").unwrap();
    let _ = req.respond(Response::from_string(body.to_string()).with_status_code(status).with_header(ct));
}

fn authenticate(engine: &Engine, req: &Request) -> Result<String, ApiError> {
    let peer = peer_name(req)?;
    engine.reload_if_changed();
    let token = header(req, "Authorization")
        .and_then(|v| v.strip_prefix("Bearer ").map(|s| s.trim().to_string()))
        .unwrap_or_default();
    let cfg = engine.cfg.read().unwrap();
    let ok = cfg
        .peers
        .get(&peer)
        .filter(|p| !p.inbound_token_sha256.is_empty())
        .is_some_and(|p| ct_eq(&p.inbound_token_sha256, &sha256_hex(&token)));
    if !ok {
        if cfg.pending_requests.get(&peer).is_some_and(|h| ct_eq(h, &sha256_hex(&token))) {
            return Err(ApiError(403, "等待对方确认".into()));
        }
        return Err(ApiError(401, "认证失败：未知同事或 Token 错误".into()));
    }
    let depth: u32 = header(req, "X-Codex-Peer-Depth").and_then(|d| d.parse().ok()).unwrap_or(0);
    if depth > 0 {
        return Err(ApiError(508, "拒绝嵌套调用：请求来自另一个被远程调用的会话".into()));
    }
    Ok(peer)
}

fn pair(engine: &Engine, req: &mut Request) -> Result<(u16, Value), ApiError> {
    engine.reload_if_changed();
    let peer = peer_name(req)?;
    let bearer = header(req, "Authorization").unwrap_or_default();
    let token = bearer.strip_prefix("Bearer ").unwrap_or("").trim();
    if header(req, "X-Codex-Peer-Depth").is_some_and(|d| d != "0") {
        return Err(ApiError(508, "禁止嵌套申请".into()));
    }
    let hash = header(req, "X-Codex-Peer-Key-Hash").unwrap_or_default();
    let mut cfg = engine.cfg.write().unwrap();
    if token.is_empty() || !ct_eq(token, &cfg.invite_token) {
        return Err(ApiError(401, "邀请码无效或已撤销".into()));
    }
    // HTTP 头只能携带 ASCII，职位以 UTF-8 编码后传输。
    let encoded = header(req, "X-Codex-Peer-Position").unwrap_or_default();
    let position = URL_SAFE_NO_PAD.decode(encoded).ok()
        .and_then(|bytes| String::from_utf8(bytes).ok())
        .ok_or_else(|| ApiError(400, "职位编码无效".into()))?;
    let mut next = cfg.clone();
    let approved = next.request_pairing(&peer, &hash, &position).map_err(|e| ApiError(409, e.to_string()))?;
    if next != *cfg {
        next.save().map_err(|_| ApiError(503, "申请未保存，请稍后重试".into()))?;
        *cfg = next;
    }
    Ok((if approved { 200 } else { 202 }, json!({"approved":approved})))
}

pub(crate) fn task_json(t: &crate::store::Task) -> Value {
    if let Some(flow) = &t.flow {
        return flow.public(t);
    }
    // 执行方尚未判断处理方式时，只返回可用于查询的编号。
    if !t.is_finished() {
        return json!({"task_id": t.id, "status": t.status, "backend": t.backend});
    }
    json!({
        "task_id": t.id,
        "status": t.status,
        "backend": t.backend,
        "thread_id": t.thread_id,
        "cwd": t.cwd,
        "sandbox": t.sandbox,
        "reply": t.reply,
        "error": t.error,
        "commands": t.commands.as_deref().map(|c| c.lines().collect::<Vec<_>>()),
        "files": t.files.as_deref().map(|c| c.lines().collect::<Vec<_>>()),
    })
}

fn handle(engine: Arc<Engine>, mut req: Request) {
    let method = req.method().clone();
    let url = req.url().split('?').next().unwrap_or("").to_string();
    let result: Result<(u16, Value), ApiError> = (|| {
        if method == Method::Post && url == "/v1/pair" {
            return pair(&engine, &mut req);
        }
        let peer = authenticate(&engine, &req)?;
        let parts: Vec<&str> = url.trim_matches('/').split('/').collect();
        match (&method, parts.as_slice()) {
            (Method::Get, ["v1", "health"]) => {
                let cfg = engine.cfg.read().unwrap().clone();
                let backends = crate::executor::available_backends(&cfg);
                Ok((200, json!({
                    "ok": true,
                    "name": cfg.name,
                    "position": cfg.position,
                    "version": VERSION,
                    "default_backend": cfg.default_backend,
                    "backends": backends,
                })))
            }
            (Method::Post, ["v1", "ask"]) => {
                let mut body = String::new();
                req.as_reader().take(1_000_000).read_to_string(&mut body)?;
                let ask: AskRequest = serde_json::from_str(&body).map_err(|e| ApiError(400, format!("请求体无效: {e}")))?;
                let t = engine.submit(&peer, ask)?;
                Ok((202, task_json(&t)))
            }
            (Method::Get, ["v1", "tasks", id]) => Ok((200, task_json(&engine.task_for_peer(&peer, id)?))),
            (Method::Post, ["v1", "tasks", id, "answer"]) => {
                #[derive(serde::Deserialize)]
                #[serde(deny_unknown_fields)]
                struct Answer { question_id: String, revision: u64, answer: String }
                let a: Answer = serde_json::from_reader(req.as_reader().take(32_768))
                    .map_err(|_|ApiError(400,"业务确认参数无效".into()))?;
                Ok((202,engine.answer_question(&peer,id,&a.question_id,a.revision,&a.answer)?))
            }
            (Method::Post, ["v1", "tasks", id, "cancel"]) => {
                let t = engine.task_for_peer(&peer, id)?;
                if t.flow.is_some() {
                    return Err(ApiError(403, "已交由执行方处理，只有执行方可停止".into()));
                }
                let cancelled = !t.is_finished() && engine.store.cancel_ordinary(id)?;
                if cancelled {engine.exec.cancel(id);}
                Ok((200, json!({"task_id": id, "cancelled": cancelled})))
            }
            _ => Err(ApiError(404, "not found".into())),
        }
    })();
    match result {
        Ok((code, v)) => respond(req, code, v),
        Err(ApiError(code, msg)) => respond(req, code, json!({"error": msg})),
    }
}
