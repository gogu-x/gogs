//! SQLite persistence: inbound thread ownership, inbound tasks (audit log), outbound thread history.

use anyhow::Result;
use crate::workflow::Flow;
mod workflow;
use rusqlite::{params, Connection, OptionalExtension, Row};
use serde::Serialize;
use std::path::Path;
use std::sync::Mutex;
use std::time::{SystemTime, UNIX_EPOCH};

const SCHEMA: &str = r#"
CREATE TABLE IF NOT EXISTS inbound_threads (
    thread_id TEXT PRIMARY KEY,
    peer TEXT NOT NULL,
    cwd TEXT NOT NULL,
    sandbox TEXT NOT NULL,
    backend TEXT NOT NULL DEFAULT 'codex',
    turns INTEGER NOT NULL DEFAULT 0,
    created_at REAL NOT NULL,
    updated_at REAL NOT NULL
);
CREATE TABLE IF NOT EXISTS tasks (
    id TEXT PRIMARY KEY,
    peer TEXT NOT NULL,
    thread_id TEXT,
    cwd TEXT NOT NULL,
    sandbox TEXT NOT NULL,
    backend TEXT NOT NULL DEFAULT 'codex',
    status TEXT NOT NULL,
    message TEXT NOT NULL,
    reply TEXT,
    error TEXT,
    commands TEXT,
    files TEXT,
    created_at REAL NOT NULL,
    finished_at REAL,
    flow TEXT,
    flow_rev INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_tasks_created ON tasks(created_at);
CREATE TABLE IF NOT EXISTS approvals (
    task_id TEXT NOT NULL,
    created_at REAL NOT NULL,
    kind TEXT NOT NULL,
    decision TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_approvals_task ON approvals(task_id);
CREATE TABLE IF NOT EXISTS outbound_tasks (
    peer TEXT NOT NULL,
    task_id TEXT NOT NULL,
    preview TEXT NOT NULL,
    counted INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (peer, task_id)
);
CREATE TABLE IF NOT EXISTS progress (
    peer TEXT NOT NULL,
    task_id TEXT NOT NULL,
    snapshot TEXT NOT NULL,
    revision INTEGER NOT NULL,
    updated_at REAL NOT NULL,
    finished INTEGER NOT NULL,
    PRIMARY KEY (peer, task_id)
);
CREATE TABLE IF NOT EXISTS outbound_threads (
    peer TEXT NOT NULL,
    thread_id TEXT NOT NULL,
    first_message TEXT,
    turns INTEGER NOT NULL DEFAULT 0,
    created_at REAL NOT NULL,
    updated_at REAL NOT NULL,
    PRIMARY KEY (peer, thread_id)
);
"#;

pub fn now() -> f64 {
    SystemTime::now().duration_since(UNIX_EPOCH).map(|d| d.as_secs_f64()).unwrap_or(0.0)
}

#[derive(Debug, Clone, Serialize)]
pub struct InboundThread {
    pub thread_id: String,
    pub peer: String,
    pub cwd: String,
    pub sandbox: String,
    pub backend: String,
    pub turns: u32,
}

#[derive(Debug, Clone, Serialize, serde::Deserialize, Default)]
pub struct Task {
    pub id: String,
    pub peer: String,
    pub thread_id: Option<String>,
    pub cwd: String,
    pub sandbox: String,
    pub backend: String,
    pub status: String,
    pub message: String,
    pub reply: Option<String>,
    pub error: Option<String>,
    pub commands: Option<String>,
    pub files: Option<String>,
    pub created_at: f64,
    pub finished_at: Option<f64>,
    #[serde(skip)]
    pub flow: Option<Flow>,
}

impl Task {
    fn from_row(r: &Row) -> rusqlite::Result<Self> {
        Ok(Self {
            id: r.get("id")?,
            peer: r.get("peer")?,
            thread_id: r.get("thread_id")?,
            cwd: r.get("cwd")?,
            sandbox: r.get("sandbox")?,
            backend: r.get("backend").unwrap_or_else(|_| "codex".into()),
            status: r.get("status")?,
            message: r.get("message")?,
            reply: r.get("reply")?,
            error: r.get("error")?,
            commands: r.get("commands")?,
            files: r.get("files")?,
            created_at: r.get("created_at")?,
            finished_at: r.get("finished_at")?,
            flow: r.get::<_,Option<String>>("flow")?.map(|text|serde_json::from_str(&text)
                .map_err(|e|rusqlite::Error::FromSqlConversionFailure(r.as_ref().column_index("flow").unwrap_or(0),rusqlite::types::Type::Text,Box::new(e)))).transpose()?,
        })
    }

    pub fn is_finished(&self) -> bool {
        matches!(self.status.as_str(), "done" | "error" | "cancelled")
    }
}

#[derive(Debug, Clone, Serialize)]
pub struct OutboundThread {
    pub peer: String,
    pub thread_id: String,
    pub first_message: String,
    pub turns: u32,
    pub updated_at: f64,
}

pub struct Store {
    db: Mutex<Connection>,
}

impl Store {
    pub fn open(path: &Path) -> Result<Self> {
        if let Some(p) = path.parent() {
            std::fs::create_dir_all(p)?;
        }
        let db = Connection::open(path)?;
        db.busy_timeout(std::time::Duration::from_secs(5))?;
        db.pragma_update(None, "journal_mode", "WAL")?;
        db.execute_batch(SCHEMA)?;
        // Lightweight migration for existing databases
        let _ = db.execute("ALTER TABLE inbound_threads ADD COLUMN backend TEXT NOT NULL DEFAULT 'codex'", []);
        let _ = db.execute("ALTER TABLE tasks ADD COLUMN backend TEXT NOT NULL DEFAULT 'codex'", []);
        for (col, ty) in [("flow","TEXT"), ("flow_rev","INTEGER NOT NULL DEFAULT 0")] {
            if db.prepare("SELECT * FROM tasks LIMIT 0")?.column_index(col).is_err() {
                if let Err(e) = db.execute(&format!("ALTER TABLE tasks ADD COLUMN {col} {ty}"), []) {
                    db.prepare("SELECT * FROM tasks LIMIT 0")?.column_index(col).map_err(|_|e)?;
                }
            }
        }
        Ok(Self { db: Mutex::new(db) })
    }

    // ---------------- inbound threads
    pub fn get_thread(&self, thread_id: &str) -> Result<Option<InboundThread>> {
        let db = self.db.lock().unwrap();
        Ok(db
            .query_row(
                "SELECT thread_id, peer, cwd, sandbox, backend, turns FROM inbound_threads WHERE thread_id=?1",
                [thread_id],
                |r| {
                    Ok(InboundThread {
                        thread_id: r.get(0)?,
                        peer: r.get(1)?,
                        cwd: r.get(2)?,
                        sandbox: r.get(3)?,
                        backend: r.get(4)?,
                        turns: r.get(5)?,
                    })
                },
            )
            .optional()?)
    }

    pub fn bind_thread(&self, thread_id: &str, peer: &str, cwd: &str, sandbox: &str, backend: &str) -> Result<()> {
        let t = now();
        self.db.lock().unwrap().execute(
            "INSERT INTO inbound_threads(thread_id, peer, cwd, sandbox, backend, turns, created_at, updated_at)
             VALUES(?1,?2,?3,?4,?5,1,?6,?6)
             ON CONFLICT(thread_id) DO UPDATE SET turns=turns+1, updated_at=excluded.updated_at",
            params![thread_id, peer, cwd, sandbox, backend, t],
        )?;
        Ok(())
    }

    // ---------------- tasks
    pub fn create_task(&self, t: &Task) -> Result<()> {
        self.db.lock().unwrap().execute(
            "INSERT INTO tasks(id, peer, thread_id, cwd, sandbox, backend, status, message, created_at)
             VALUES(?1,?2,?3,?4,?5,?6,?7,?8,?9)",
            params![t.id, t.peer, t.thread_id, t.cwd, t.sandbox, t.backend, t.status, t.message, t.created_at],
        )?;
        Ok(())
    }

    pub fn set_running(&self, id: &str) -> Result<()> {
        let changed = self.db.lock().unwrap().execute(
            "UPDATE tasks SET status='running' WHERE id=?1 AND flow IS NULL AND finished_at IS NULL", [id])?;
        anyhow::ensure!(changed == 1, "任务已结束");
        Ok(())
    }

    // 同一条 SQL 决定取消和接手谁先完成，禁止过期的远程取消信号打断后续私有会话。
    pub fn cancel_ordinary(&self, id: &str) -> Result<bool> {
        Ok(self.db.lock().unwrap().execute(
            "UPDATE tasks SET status='cancelled',finished_at=?2,error='发起方已取消'
             WHERE id=?1 AND flow IS NULL AND finished_at IS NULL", params![id, now()])? == 1)
    }

    // 只记录类别和结果，命令参数、补丁和权限详情不写入审批日志。
    pub fn log_approval(&self, id: &str, kind: &str, decision: &str) -> Result<()> {
        self.db.lock().unwrap().execute(
            "INSERT INTO approvals VALUES(?1,?2,?3,?4)", params![id, now(), kind, decision],
        )?;
        Ok(())
    }

    pub fn approval_log(&self, id: &str) -> Result<Vec<(f64, String, String)>> {
        let db = self.db.lock().unwrap();
        let mut stmt = db.prepare("SELECT created_at,kind,decision FROM approvals WHERE task_id=?1 ORDER BY rowid")?;
        let rows = stmt.query_map([id], |r| Ok((r.get(0)?, r.get(1)?, r.get(2)?)))?;
        Ok(rows.collect::<rusqlite::Result<_>>()?)
    }

    pub fn set_waiting(&self, id: &str, waiting: bool) -> Result<bool> {
        let status = if waiting { "waiting_approval" } else { "running" };
        Ok(self.db.lock().unwrap().execute(
            "UPDATE tasks SET status=?2 WHERE id=?1 AND status IN ('running','waiting_approval')",
            params![id, status],
        )? == 1)
    }

    pub fn finish_task(
        &self,
        id: &str,
        status: &str,
        thread_id: Option<&str>,
        reply: Option<&str>,
        error: Option<&str>,
        commands: Option<&str>,
        files: Option<&str>,
    ) -> Result<()> {
        self.db.lock().unwrap().execute(
            "UPDATE tasks SET status=?2, thread_id=COALESCE(?3, thread_id), reply=?4, error=?5,
             commands=?6, files=?7, finished_at=?8 WHERE id=?1 AND flow IS NULL AND finished_at IS NULL",
            params![id, status, thread_id, reply, error, commands, files, now()],
        )?;
        Ok(())
    }

    pub fn get_task(&self, id: &str) -> Result<Option<Task>> {
        let db = self.db.lock().unwrap();
        Ok(db.query_row("SELECT * FROM tasks WHERE id=?1", [id], Task::from_row).optional()?)
    }

    pub fn recent_tasks(&self, limit: usize) -> Result<Vec<Task>> {
        let db = self.db.lock().unwrap();
        let mut st = db.prepare("SELECT * FROM tasks ORDER BY (flow IS NOT NULL AND finished_at IS NULL) DESC,created_at DESC LIMIT ?1")?;
        let rows = st.query_map([limit as i64], Task::from_row)?;
        Ok(rows.filter_map(|r| r.ok()).collect())
    }

    pub fn fail_stale_tasks(&self) -> Result<()> {
        self.db.lock().unwrap().execute(
            "UPDATE tasks SET status='blocked',flow_rev=flow_rev+1,flow=json_set(flow,'$.revision',flow_rev+1),
             error='执行曾中断，请核对本地工作区后继续' WHERE flow IS NOT NULL AND status IN ('running','waiting_approval')", [])?;
        self.db.lock().unwrap().execute(
            "UPDATE tasks SET status='error', error='服务重启，任务中断', finished_at=?1
             WHERE flow IS NULL AND status IN ('queued','running','waiting_approval')",
            [now()],
        )?;
        Ok(())
    }

    // ---------------- outbound threads
    // MCP 等待审批时会先返回任务 ID，保留首条摘要供后续 get_reply 使用。
    pub fn track_outbound(&self, peer: &str, id: &str, message: &str) -> Result<()> {
        let preview = message.chars().take(200).collect::<String>();
        self.db.lock().unwrap().execute(
            "INSERT OR IGNORE INTO outbound_tasks(peer, task_id, preview) VALUES(?1,?2,?3)",
            params![peer, id, preview],
        )?;
        Ok(())
    }

    pub fn record_outbound(&self, peer: &str, id: &str, thread_id: &str) -> Result<()> {
        let mut db = self.db.lock().unwrap();
        let tx = db.transaction()?;
        let first: Option<String> = tx.query_row(
            "SELECT preview FROM outbound_tasks WHERE peer=?1 AND task_id=?2 AND counted=0",
            params![peer, id], |r| r.get(0),
        ).optional()?;
        let Some(first) = first else { return Ok(()) };
        let t = now();
        tx.execute(
            "INSERT INTO outbound_threads(peer, thread_id, first_message, turns, created_at, updated_at)
             VALUES(?1,?2,?3,1,?4,?4)
             ON CONFLICT(peer, thread_id) DO UPDATE SET turns=turns+1, updated_at=excluded.updated_at",
            params![peer, thread_id, first, t],
        )?;
        tx.execute("UPDATE outbound_tasks SET counted=1,preview='' WHERE peer=?1 AND task_id=?2", params![peer,id])?;
        tx.commit()?;
        Ok(())
    }

    pub fn list_outbound(&self, peer: Option<&str>, limit: usize) -> Result<Vec<OutboundThread>> {
        let db = self.db.lock().unwrap();
        let mut st = db.prepare(
            "SELECT peer, thread_id, COALESCE(first_message,''), turns, updated_at FROM outbound_threads
             WHERE (?1 IS NULL OR peer=?1) ORDER BY updated_at DESC LIMIT ?2",
        )?;
        let rows = st.query_map(params![peer, limit as i64], |r| {
            Ok(OutboundThread {
                peer: r.get(0)?,
                thread_id: r.get(1)?,
                first_message: r.get(2)?,
                turns: r.get(3)?,
                updated_at: r.get(4)?,
            })
        })?;
        Ok(rows.filter_map(|r| r.ok()).collect())
    }
}
