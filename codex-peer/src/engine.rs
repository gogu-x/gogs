//! Engine: validates inbound requests and runs them on the local Codex (async tasks, per-thread
//! serialization, global concurrency limit, per-peer rate limit).

mod workflow;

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
#[serde(deny_unknown_fields)]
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
#[derive(Debug)]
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
    pub approvals: Arc<crate::approval::Hub>,
    first_listen: std::sync::Once,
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
        let exec = Arc::new(Executor::new());
        exec.prewarm_codex(cfg.read().unwrap().clone());
        Arc::new(Self {
            cfg,
            store,
            exec,
            approvals: Default::default(),
            first_listen: std::sync::Once::new(),
            sem: Semaphore { count: Mutex::new(0), cv: Condvar::new() },
            thread_locks: Mutex::new(HashMap::new()),
            rate: Mutex::new(HashMap::new()),
            cfg_mtime: Mutex::new(cfg_mtime()),
        })
    }

    // 第二个桌面窗口未能监听时，不能把正在接收的窗口里的任务当成中断任务。
    pub fn on_listening(self: &Arc<Self>) {
        self.first_listen.call_once(|| {
            let _ = self.store.fail_stale_tasks();
            if let Ok(tasks) = self.store.queued_steps() {
                for t in tasks { self.resume_flow(t); }
            }
        });
    }

    pub fn shutdown(&self) {
        self.approvals.close();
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
                if self.store.private_thread(tid, "")? {
                    return Err(ApiError(403, "执行方内部会话不可直接续聊，请按任务编号查询进度".into()));
                }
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
        std::thread::spawn(move || me.run_task(t, cwd, peer_cfg.inbound_token_sha256));
        Ok(task)
    }

    fn run_task(self: Arc<Self>, task: Task, cwd: PathBuf, identity: String) {
        let lock_key = task.thread_id.clone().unwrap_or_else(|| task.id.clone());
        let lock = self.thread_locks.lock().unwrap().entry(lock_key.clone()).or_default().clone();
        let _guard = lock.lock().unwrap();
        if task.flow.is_some() {
            self.run_flow(task);
        } else {
            self.execute_task(task, cwd, identity);
        }
        drop(_guard);
        drop(lock);
        let mut locks = self.thread_locks.lock().unwrap();
        if locks.get(&lock_key).is_some_and(|l| Arc::strong_count(l) <= 1) {
            locks.remove(&lock_key);
        }
    }

    fn execute_task(&self, task: Task, cwd: PathBuf, identity: String) {
        let max = self.cfg.read().unwrap().max_concurrency;
        self.sem.acquire(max);
        self.reload_if_changed();
        let cfg = self.cfg.read().unwrap().clone();
        if !cfg.peers.get(&task.peer).is_some_and(|p| p.inbound_token_sha256 == identity
            && !identity.is_empty() && (task.sandbox != "workspace-write" || p.allow_write))
            || cfg.resolve_cwd(Some(&task.cwd)).ok().as_ref() != Some(&cwd)
        {
            self.sem.release();
            let _ = self.store.finish_task(&task.id, "error", None, None, Some("排队期间授权或目录已变更"), None, None);
            return;
        }
        let turn = crate::approval::Turn::new(self.approvals.clone(), self.store.clone(), self.cfg.clone(), &task, identity.clone());
        if self.store.set_running(&task.id).is_err() {
            self.sem.release();
            return;
        }
        if cfg.desktop_notify {
            let preview: String = task.message.chars().take(60).collect::<String>().replace('\n', " ");
            crate::executor::send_notification(
                &format!("Codex Peer · 收到 {} 的请求 [{}]", task.peer, task.backend),
                &preview,
            );
        }

        let prompt = if task.backend == "custom" {
            Ok(INBOUND_TEMPLATE.replace("{peer}", &task.peer).replace("{cwd}", &task.cwd).replace("{message}", &task.message))
        } else {
            crate::skill::prompt(&task, cfg.max_turns_per_thread)
        };
        let res = prompt.and_then(|prompt| self.exec.run_turn(
            &task.id,
            &cfg,
            &task.backend,
            &prompt,
            &cwd,
            &task.sandbox,
            task.thread_id.as_deref(),
            Duration::from_secs(cfg.turn_timeout_sec.max(10)),
            Some(turn.clone()),
        ));
        turn.stop();
        self.sem.release();
        let result = res.and_then(|r| {
            let flow = if task.backend == "custom" { None } else { crate::workflow::Flow::start(&r.reply, &identity)? };
            Ok((r, flow))
        });
        match result {
            Ok((r, Some(flow))) => self.begin_flow(task, r, flow),
            Ok((r, None)) => {
                if self.store.private_thread(&r.thread_id, "").unwrap_or(true) {
                    let _ = self.store.finish_task(&task.id,"error",None,None,Some("会话归属冲突"),None,None);
                    return;
                }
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
    }

    pub fn task_for_peer(&self, peer: &str, id: &str) -> Result<Task, ApiError> {
        let t = self.store.get_task(id)?.ok_or_else(|| ApiError(404, "任务不存在".into()))?;
        if t.peer != peer || t.flow.as_ref().is_some_and(|f| {
            !self.cfg.read().unwrap().peers.get(peer).is_some_and(|p|p.inbound_token_sha256 == f.identity)
        }) {
            return Err(ApiError(404, "任务不存在".into()));
        }
        Ok(t)
    }

    pub fn cancel(&self, id: &str) -> bool {
        if let Ok(Some(mut t)) = self.store.get_task(id) {
            if t.flow.is_some() {
                if t.is_finished() { return false; }
                let prev = std::mem::replace(&mut t.status, "cancelled".into());
                let f = t.flow.as_mut().unwrap();
                f.question = None;
                f.log("执行方已停止");
                if self.store.save_step(&mut t, &prev).is_err() { return false; }
                if matches!(prev.as_str(), "running" | "waiting_approval") { self.exec.cancel(id); }
                return true;
            }
        }
        self.exec.cancel(id)
    }
}
