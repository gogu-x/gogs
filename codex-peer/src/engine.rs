//! Engine: validates inbound requests and runs them on the local Codex (async tasks, per-thread
//! serialization, global concurrency limit, per-peer rate limit).

use crate::config::Config;
use crate::executor::{Executor, INBOUND_TEMPLATE};
use crate::store::{now, Store, Task};
use anyhow::Result;
use serde::Deserialize;
use std::collections::{HashMap, VecDeque};
use std::path::PathBuf;
use std::sync::{Arc, Condvar, Mutex, RwLock};
use std::time::{Duration, Instant};

#[derive(Debug, Deserialize, Default)]
pub struct AskRequest {
    pub message: String,
    #[serde(default)]
    pub thread_id: Option<String>,
    #[serde(default)]
    pub cwd: Option<String>,
    #[serde(default)]
    pub backend: Option<String>,
    #[serde(default)]
    pub write: bool,
}

/// Error with HTTP status.
pub struct ApiError(pub u16, pub String);

impl<E: std::fmt::Display> From<E> for ApiError {
    fn from(e: E) -> Self {
        ApiError(500, e.to_string())
    }
}

struct Semaphore {
    count: Mutex<usize>,
    cv: Condvar,
}

impl Semaphore {
    fn acquire(&self, max: usize) {
        let mut c = self.count.lock().unwrap();
        while *c >= max.max(1) {
            c = self.cv.wait(c).unwrap();
        }
        *c += 1;
    }
    fn release(&self) {
        *self.count.lock().unwrap() -= 1;
        self.cv.notify_one();
    }
}

pub struct Engine {
    pub cfg: Arc<RwLock<Config>>,
    pub store: Arc<Store>,
    pub exec: Arc<Executor>,
    sem: Semaphore,
    thread_locks: Mutex<HashMap<String, Arc<Mutex<()>>>>,
    rate: Mutex<HashMap<String, VecDeque<Instant>>>,
    cfg_mtime: Mutex<Option<std::time::SystemTime>>,
}

fn cfg_mtime() -> Option<std::time::SystemTime> {
    std::fs::metadata(crate::config::config_path()).and_then(|m| m.modified()).ok()
}

impl Engine {
    /// Pick up config changes written by another process (CLI / GUI).
    pub fn reload_if_changed(&self) {
        let m = cfg_mtime();
        let mut last = self.cfg_mtime.lock().unwrap();
        if m.is_some() && m != *last {
            let mut current = self.cfg.write().unwrap();
            if let Ok(c) = Config::load() {
                *current = c;
                *last = m;
            }
        }
    }

    pub fn new(cfg: Arc<RwLock<Config>>, store: Arc<Store>) -> Arc<Self> {
        let _ = store.fail_stale_tasks();
        let exec = Arc::new(Executor::new());
        exec.prewarm_codex(cfg.read().unwrap().clone());
        Arc::new(Self {
            cfg,
            store,
            exec,
            sem: Semaphore { count: Mutex::new(0), cv: Condvar::new() },
            thread_locks: Mutex::new(HashMap::new()),
            rate: Mutex::new(HashMap::new()),
            cfg_mtime: Mutex::new(cfg_mtime()),
        })
    }

    pub fn shutdown(&self) {
        self.exec.shutdown();
    }

    fn check_rate(&self, peer: &str, max: u32) -> Result<(), ApiError> {
        let mut rate = self.rate.lock().unwrap();
        let q = rate.entry(peer.to_string()).or_default();
        let hour = Duration::from_secs(3600);
        while q.front().is_some_and(|t| t.elapsed() > hour) {
            q.pop_front();
        }
        if q.len() as u32 >= max {
            return Err(ApiError(429, format!("请求过于频繁：每小时最多 {max} 次")));
        }
        q.push_back(Instant::now());
        Ok(())
    }

    /// Validate and enqueue an inbound request from an authenticated peer.
    pub fn submit(self: &Arc<Self>, peer: &str, req: AskRequest) -> Result<Task, ApiError> {
        let cfg = self.cfg.read().unwrap().clone();
        if req.message.trim().is_empty() {
            return Err(ApiError(400, "message 不能为空".into()));
        }
        if req.message.len() > 200_000 {
            return Err(ApiError(413, "message 过长".into()));
        }
        let peer_cfg = cfg.peers.get(peer).cloned().unwrap_or_default();
        // 续聊也按本次请求和当前授权决定权限，不能沿用历史写权限。
        if req.write && !peer_cfg.allow_write {
            return Err(ApiError(403, "对方未允许你执行写操作（只读模式）".into()));
        }
        let sandbox = if req.write { "workspace-write" } else { "read-only" };
        let (cwd, backend, thread_id) = match req.thread_id.as_deref().filter(|t| !t.is_empty()) {
            Some(tid) => {
                let th = self
                    .store
                    .get_thread(tid)?
                    .ok_or_else(|| ApiError(404, format!("会话 {tid} 不存在")))?;
                if th.peer != peer {
                    return Err(ApiError(403, "该会话不属于你".into()));
                }
                if th.turns >= cfg.max_turns_per_thread {
                    return Err(ApiError(429, format!("该会话已达到最大轮数 {}，请新开会话", cfg.max_turns_per_thread)));
                }
                // Re-check the directory is still allowed.
                let cwd = cfg.resolve_cwd(Some(&th.cwd)).map_err(|e| ApiError(403, e.to_string()))?;
                (cwd, th.backend, Some(tid.to_string()))
            }
            None => {
                let cwd = cfg.resolve_cwd(req.cwd.as_deref()).map_err(|e| ApiError(403, e.to_string()))?;
                let backend = req
                    .backend
                    .as_deref()
                    .map(str::trim)
                    .filter(|b| !b.is_empty())
                    .unwrap_or(&cfg.default_backend)
                    .to_string();
                if !matches!(backend.as_str(), "codex" | "claude" | "antigravity" | "kiro" | "custom") {
                    return Err(ApiError(400, format!("不支持的后端: {backend}（支持 codex / claude / antigravity / kiro / custom）")));
                }
                (cwd, backend, None)
            }
        };
        self.check_rate(peer, cfg.max_requests_per_hour)?;

        let task = Task {
            id: uuid::Uuid::new_v4().to_string(),
            peer: peer.to_string(),
            thread_id: thread_id.clone(),
            cwd: cwd.display().to_string(),
            sandbox: sandbox.to_string(),
            backend,
            status: "queued".into(),
            message: req.message.clone(),
            created_at: now(),
            ..Default::default()
        };
        self.store.create_task(&task)?;

        let me = self.clone();
        let t = task.clone();
        std::thread::spawn(move || me.run_task(t, cwd));
        Ok(task)
    }

    fn run_task(self: Arc<Self>, task: Task, cwd: PathBuf) {
        let cfg = self.cfg.read().unwrap().clone();
        let lock_key = task.thread_id.clone().unwrap_or_else(|| task.id.clone());
        let lock = self.thread_locks.lock().unwrap().entry(lock_key.clone()).or_default().clone();
        let _guard = lock.lock().unwrap();
        self.sem.acquire(cfg.max_concurrency);
        let _ = self.store.set_running(&task.id);
        if cfg.desktop_notify {
            let preview: String = task.message.chars().take(60).collect::<String>().replace('\n', " ");
            crate::executor::send_notification(
                &format!("Codex Peer · 收到 {} 的请求 [{}]", task.peer, task.backend),
                &preview,
            );
        }

        let prompt = INBOUND_TEMPLATE
            .replace("{peer}", &task.peer)
            .replace("{cwd}", &task.cwd)
            .replace("{message}", &task.message);
        let res = self.exec.run_turn(
            &task.id,
            &cfg,
            &task.backend,
            &prompt,
            &cwd,
            &task.sandbox,
            task.thread_id.as_deref(),
            Duration::from_secs(cfg.turn_timeout_sec.max(10)),
        );
        self.sem.release();
        match res {
            Ok(r) => {
                let _ = self.store.bind_thread(&r.thread_id, &task.peer, &task.cwd, &task.sandbox, &task.backend);
                let cmds = (!r.commands.is_empty()).then(|| r.commands.join("\n"));
                let files = (!r.files.is_empty()).then(|| r.files.join("\n"));
                let _ = self.store.finish_task(
                    &task.id,
                    "done",
                    Some(&r.thread_id),
                    Some(&r.reply),
                    None,
                    cmds.as_deref(),
                    files.as_deref(),
                );
                if cfg.desktop_notify {
                    let preview: String = r.reply.chars().take(80).collect::<String>().replace('\n', " ");
                    crate::executor::send_notification(
                        &format!("Codex Peer · {} 的请求已完成 [{}]", task.peer, task.backend),
                        &preview,
                    );
                }
            }
            Err(e) => {
                let msg = e.to_string();
                let status = if msg.contains("任务已取消") { "cancelled" } else { "error" };
                let _ = self.store.finish_task(&task.id, status, None, None, Some(&msg), None, None);
                if cfg.desktop_notify && status == "error" {
                    crate::executor::send_notification(
                        &format!("Codex Peer · {} 的请求失败 [{}]", task.peer, task.backend),
                        &msg,
                    );
                }
            }
        }
        drop(_guard);
        let mut locks = self.thread_locks.lock().unwrap();
        if locks.get(&lock_key).is_some_and(|l| Arc::strong_count(l) <= 1) {
            locks.remove(&lock_key);
        }
    }

    pub fn task_for_peer(&self, peer: &str, id: &str) -> Result<Task, ApiError> {
        let t = self.store.get_task(id)?.ok_or_else(|| ApiError(404, "任务不存在".into()))?;
        if t.peer != peer {
            return Err(ApiError(404, "任务不存在".into()));
        }
        Ok(t)
    }

    pub fn cancel(&self, id: &str) -> bool {
        self.exec.cancel(id)
    }
}
