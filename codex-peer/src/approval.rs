//! 审批只在执行方进程内流转。每个任务单独持有临时授权，不沿用会话历史。
pub mod acp;
pub mod claude;
pub mod codex;
mod shell;
use crate::{
    config::Config,
    store::{Store, Task},
};
pub use codex::CodexApprovals;
use eframe::egui;
use serde::{Deserialize, Serialize};
use serde_json::Value;
use std::{
    collections::HashSet,
    path::{Component, Path},
    sync::{
        atomic::{AtomicBool, Ordering},
        mpsc, Arc, Mutex, RwLock,
    },
    time::{Duration, Instant},
};

#[derive(Clone, Debug, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct Policy {
    pub command: bool,
    pub read: bool,
    pub write: bool,
    pub network: bool,
    pub timeout_sec: u64,
    pub pause_timer: bool,
}
impl Default for Policy {
    fn default() -> Self {
        Self {
            command: true,
            read: true,
            write: true,
            network: true,
            timeout_sec: 180,
            pause_timer: true,
        }
    }
}

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
enum Kind {
    Command,
    Delete,
    Read,
    Write,
    Network,
}
impl Kind {
    fn label(self) -> &'static str {
        match self {
            Self::Command => "执行命令",
            Self::Delete => "删除操作",
            Self::Read => "读取文件",
            Self::Write => "修改文件",
            Self::Network => "网络访问",
        }
    }
    fn enabled(self, p: &Policy) -> bool {
        match self {
            Self::Command => p.command,
            Self::Delete => false,
            Self::Read => p.read,
            Self::Write => p.write,
            Self::Network => p.network,
        }
    }
}

#[derive(Clone, Copy, PartialEq, Debug)]
pub enum Decision {
    Deny,
    Closed,
    Escape,
    Once,
    Same,
}

struct Operation {
    kinds: Vec<Kind>,
    detail: Value,
    paths: Vec<String>,
    command_preview: Option<String>,
    turn_scope: bool,
}
impl Operation {
    fn new(kind: Kind, detail: Value) -> Self {
        Self {
            kinds: vec![kind],
            detail,
            paths: vec![],
            command_preview: None,
            turn_scope: false,
        }
    }
    fn label(&self) -> String {
        self.kinds.iter().map(|k| k.label()).collect::<Vec<_>>().join("、")
    }
}

pub struct Prompt {
    pub id: uuid::Uuid,
    pub task: Arc<Task>,
    pub label: String,
    pub detail: String,
    pub command_preview: Option<String>,
    pub reason: String,
    pub turn_scope: bool,
    pub deadline: Instant,
}

struct Entry {
    prompt: Arc<Prompt>,
    tx: mpsc::Sender<Decision>,
    #[cfg(target_os = "linux")]
    inline: bool,
}
#[derive(Default)]
pub struct Hub {
    ui: Mutex<Option<egui::Context>>,
    queue: Mutex<Vec<Entry>>,
    #[cfg(target_os = "linux")]
    desktop: Mutex<Option<mpsc::SyncSender<()>>>,
}
impl Hub {
    pub fn attach(&self, ctx: egui::Context) {
        *self.ui.lock().unwrap() = Some(ctx);
    }
    #[cfg(target_os = "linux")]
    pub fn attach_desktop(&self, wake: mpsc::SyncSender<()>) {
        *self.desktop.lock().unwrap() = Some(wake);
    }
    pub fn close(&self) {
        #[cfg(target_os = "linux")]
        self.desktop.lock().unwrap().take();
        self.ui.lock().unwrap().take();
        self.queue.lock().unwrap().clear();
    }
    pub fn front(&self) -> Option<(Arc<Prompt>, usize)> {
        let q = self.queue.lock().unwrap();
        q.first().map(|e| (e.prompt.clone(), q.len()))
    }
    #[cfg(target_os = "linux")]
    pub fn fallback_to_main(&self, id: uuid::Uuid) -> bool {
        {
            let mut queue = self.queue.lock().unwrap();
            let Some(entry) = queue
                .first_mut()
                .filter(|e| e.prompt.id == id && e.prompt.deadline > Instant::now())
            else {
                return false;
            };
            entry.inline = true;
        }
        if let Some(ctx) = self.ui.lock().unwrap().as_ref() {
            ctx.request_repaint_of(egui::ViewportId::ROOT);
        }
        true
    }
    #[cfg(target_os = "linux")]
    pub fn inline_front(&self) -> Option<(Arc<Prompt>, usize)> {
        let q = self.queue.lock().unwrap();
        q.first().filter(|e| e.inline).map(|e| (e.prompt.clone(), q.len()))
    }
    pub fn decide(&self, id: uuid::Uuid, decision: Decision) {
        let mut q = self.queue.lock().unwrap();
        if q.first().is_some_and(|e| e.prompt.id == id) {
            let entry = q.remove(0);
            if Instant::now() < entry.prompt.deadline {
                let _ = entry.tx.send(decision);
            }
        }
    }
}

#[derive(Default)]
struct Wait {
    count: usize,
    since: Option<Instant>,
    paused: Duration,
}
pub struct Turn {
    hub: Arc<Hub>,
    store: Arc<Store>,
    cfg: Arc<RwLock<Config>>,
    task: Arc<Task>,
    identity: String,
    stopped: AtomicBool,
    remembered: Mutex<HashSet<String>>,
    wait: Mutex<Wait>,
    pause: bool,
}

impl Turn {
    pub fn new(hub: Arc<Hub>, store: Arc<Store>, cfg: Arc<RwLock<Config>>, task: &Task, identity: String) -> Arc<Self> {
        let pause = cfg.read().unwrap().approvals.pause_timer;
        Arc::new(Self {
            hub,
            store,
            cfg,
            task: Arc::new(task.clone()),
            identity,
            stopped: AtomicBool::new(false),
            remembered: Default::default(),
            wait: Default::default(),
            pause,
        })
    }
    pub fn interactive(&self) -> bool {
        self.hub.ui.lock().unwrap().is_some() && !self.stopped.load(Ordering::SeqCst)
    }
    pub fn stop(&self) {
        self.stopped.store(true, Ordering::SeqCst);
        self.hub
            .queue
            .lock()
            .unwrap()
            .retain(|e| e.prompt.task.id != self.task.id);
    }
    pub fn elapsed(&self, start: Instant) -> Duration {
        if !self.pause {
            return start.elapsed();
        }
        let w = self.wait.lock().unwrap();
        start
            .elapsed()
            .saturating_sub(w.paused + w.since.map_or(Duration::ZERO, |s| s.elapsed()))
    }
    fn allowed(&self, op: &Operation) -> bool {
        let cfg = self.cfg.read().unwrap();
        let Some(peer) = cfg.peers.get(&self.task.peer) else {
            return false;
        };
        if self.identity.is_empty()
            || peer.inbound_token_sha256 != self.identity
            || cfg.resolve_cwd(Some(&self.task.cwd)).ok().as_deref() != Some(Path::new(&self.task.cwd))
            || (self.task.sandbox == "workspace-write" && !peer.allow_write)
            || op.kinds.is_empty()
            || !op.kinds.iter().all(|k| k.enabled(&cfg.approvals))
            || (op.kinds.contains(&Kind::Write) && self.task.sandbox != "workspace-write")
        {
            return false;
        }
        op.paths.iter().all(|p| inside(Path::new(&self.task.cwd), p))
    }
    fn audit(&self, kind: &str, decision: &str) -> bool {
        self.store.log_approval(&self.task.id, kind, decision).is_ok()
    }
    fn ask(self: &Arc<Self>, op: Operation, reason: &str) -> Ticket {
        let label = op.label();
        let key = crate::config::sha256_hex(&format!("{}:{}:{}", label, op.turn_scope, op.detail));
        let mut ticket = Ticket {
            turn: self.clone(),
            op,
            key,
            pending: None,
            immediate: false,
        };
        // 删除优先于本任务内的复用授权，任何后端、任何任务均不可通过弹窗放行。
        if ticket.op.kinds.contains(&Kind::Delete) {
            self.audit("删除操作", "已拦截，本次申请未执行");
            if self.interactive() && self.cfg.read().unwrap().desktop_notify {
                crate::executor::send_notification(
                    "Codex Peer · 已拦截删除操作",
                    &format!("{} · 本次申请未执行", self.task.peer),
                );
            }
            return ticket;
        }
        if !self.interactive() || !self.allowed(&ticket.op) {
            self.audit(&label, "权限或工作区限制，已拒绝");
            return ticket;
        }
        if self.remembered.lock().unwrap().contains(&ticket.key) {
            ticket.immediate = self.audit(&label, "本任务相同操作");
            return ticket;
        }
        let (timeout, notify) = {
            let cfg = self.cfg.read().unwrap();
            (
                Duration::from_secs(cfg.approvals.timeout_sec.clamp(1, 600)),
                cfg.desktop_notify,
            )
        };
        let (tx, rx) = mpsc::channel();
        let prompt = Arc::new(Prompt {
            id: uuid::Uuid::new_v4(),
            task: self.task.clone(),
            label,
            command_preview: ticket.op.command_preview.take(),
            detail: serde_json::to_string_pretty(&ticket.op.detail).unwrap_or_default(),
            reason: reason.to_owned(),
            turn_scope: ticket.op.turn_scope,
            deadline: Instant::now() + timeout,
        });
        let ui = self.hub.ui.lock().unwrap();
        let Some(ctx) = ui.clone() else { return ticket };
        {
            let mut w = self.wait.lock().unwrap();
            let mut q = self.hub.queue.lock().unwrap();
            if self.stopped.load(Ordering::SeqCst) {
                return ticket;
            }
            if w.count == 0 {
                if !self.store.set_waiting(&self.task.id, true).unwrap_or(false) {
                    return ticket;
                }
                w.since = Some(Instant::now());
            }
            w.count += 1;
            q.push(Entry {
                prompt: prompt.clone(),
                tx,
                #[cfg(target_os = "linux")]
                inline: false,
            });
        }
        drop(ui);
        #[cfg(target_os = "linux")]
        if let Some(wake) = self.hub.desktop.lock().unwrap().as_ref() {
            let _ = wake.try_send(());
        }
        if notify {
            crate::executor::send_notification(
                "Codex Peer · 等待本机审批",
                &format!("{} · {} · 请在桌面端确认", self.task.peer, prompt.label),
            );
        }
        // Wayland 会将窗口提醒转换为激活请求，可能把用户带回主窗口所在桌面。
        ctx.request_repaint_of(egui::ViewportId::ROOT);
        ticket.pending = Some((prompt, rx));
        ticket
    }
}

// 包括尚未创建的文件。逐级解析已有父目录，拒绝软链接、敏感目录和相对越界。
fn inside(root: &Path, target: &str) -> bool {
    let raw = Path::new(target);
    if target.is_empty() || target.contains(['*', '?', '\0']) {
        return false;
    }
    let Ok(relative) = root.join(raw).strip_prefix(root).map(Path::to_owned) else {
        return false;
    };
    let mut path = root.to_owned();
    for part in relative.components() {
        let Component::Normal(name) = part else { return false };
        let n = name.to_string_lossy().to_ascii_lowercase();
        if matches!(
            n.as_str(),
            ".git" | ".kiro" | ".codex" | ".codex-peer" | ".ssh" | ".aws"
        ) || n.starts_with(".env")
            || n.ends_with(".pem")
            || n.ends_with(".key")
            || n.contains([':', '\\'])
        {
            return false;
        }
        path.push(name);
        match path.symlink_metadata() {
            Ok(m) if m.is_symlink() || !dunce::canonicalize(&path).is_ok_and(|p| p.starts_with(root)) => return false,
            Err(e) if e.kind() != std::io::ErrorKind::NotFound => return false,
            _ => {}
        }
    }
    true
}

struct Ticket {
    turn: Arc<Turn>,
    op: Operation,
    key: String,
    pending: Option<(Arc<Prompt>, mpsc::Receiver<Decision>)>,
    immediate: bool,
}

impl Ticket {
    fn poll(&mut self) -> Option<bool> {
        let Some((p, rx)) = &self.pending else {
            return Some(self.immediate && self.turn.interactive() && self.turn.allowed(&self.op));
        };
        let mut remember = false;
        let (allow, note) = if self.turn.stopped.load(Ordering::SeqCst) || !self.turn.interactive() {
            (false, "任务中止")
        } else if Instant::now() >= p.deadline {
            (false, "超时拒绝")
        } else {
            match rx.try_recv() {
                Err(mpsc::TryRecvError::Empty) => return None,
                Err(_) => (false, "申请撤销"),
                Ok(Decision::Deny) => (false, "手动拒绝"),
                Ok(Decision::Closed) => (false, "关闭审批窗口，已拒绝"),
                Ok(Decision::Escape) => (false, "按 Esc 拒绝"),
                Ok(_) if !self.turn.allowed(&self.op) => (false, "权限已变更"),
                Ok(Decision::Same) if !p.turn_scope => {
                    remember = true;
                    (true, "本任务相同操作")
                }
                Ok(_) if p.turn_scope => (true, "允许本轮"),
                Ok(_) => (true, "仅本次允许"),
            }
        };
        let granted = self.finish(note) && allow;
        if granted && remember {
            self.turn.remembered.lock().unwrap().insert(self.key.clone());
        }
        Some(granted)
    }
    fn finish(&mut self, note: &str) -> bool {
        let Some((p, _)) = self.pending.take() else {
            return false;
        };
        let turn = &self.turn;
        let mut w = turn.wait.lock().unwrap();
        turn.hub.queue.lock().unwrap().retain(|e| e.prompt.id != p.id);
        w.count -= 1;
        if w.count == 0 {
            if let Some(s) = w.since.take() {
                w.paused += s.elapsed();
            }
            let _ = turn.store.set_waiting(&turn.task.id, false);
        }
        drop(w);
        // 超时、撤回或取消也应及时销毁桌面窗口，即使主窗口没有收到输入。
        if let Some(ctx) = turn.hub.ui.lock().unwrap().clone() {
            ctx.request_repaint_of(egui::ViewportId::ROOT);
        }
        turn.audit(&p.label, note)
    }
}
impl Drop for Ticket {
    fn drop(&mut self) {
        self.finish("申请撤销");
    }
}

// 这里只决定是否送交执行方审批，命令和工作目录原样保留。后端仍负责自己的沙箱。
fn command(cmd: &str, cwd: &str, detail: Value) -> Option<Operation> {
    if cmd.trim().is_empty() || cmd.chars().any(|c| c.is_control() && !matches!(c, '\t' | '\n' | '\r')) {
        return None;
    }
    let mut op = Operation::new(Kind::Command, detail);
    op.paths.push(cwd.into());
    op.command_preview = Some(format!("{cmd}\n目录  {cwd}"));
    shell::inspect(&mut op, cmd, cwd);
    Some(op)
}

#[cfg(test)]
mod tests;
