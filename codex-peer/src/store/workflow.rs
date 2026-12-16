//! 阶段和任务状态在同一次 SQLite 写入中提交，防止重复答复或过期执行结果覆盖新状态。
use super::*;
use anyhow::ensure;
use serde_json::Value;

impl Store {
    // 调用方不等待首轮时，先保存编号。只有执行方接手后才显示进度卡片。
    pub fn follow_pending(&self, peer: &str, id: &str) -> Result<()> {
        let data = serde_json::json!({"task_id":id,"revision":0});
        self.db.lock().unwrap().execute(
            "INSERT OR IGNORE INTO progress VALUES(?1,?2,?3,0,?4,0)",
            params![peer, id, data.to_string(), now()],
        )?;
        Ok(())
    }
    pub fn stop_pending(&self, peer: &str, id: &str) -> Result<()> {
        self.db.lock().unwrap().execute(
            "DELETE FROM progress WHERE peer=?1 AND task_id=?2 AND revision=0",
            params![peer, id],
        )?;
        Ok(())
    }
    pub fn save_step(&self, t: &mut Task, previous: &str) -> Result<()> {
        let finished = t.is_finished().then(now);
        let f = t.flow.as_mut().ok_or_else(|| anyhow::anyhow!("缺少执行记录"))?;
        let old = f.revision;
        f.revision += 1;
        f.updated = now();
        let data = serde_json::to_string(f)?;
        let changed = self.db.lock().unwrap().execute(
            "UPDATE tasks SET status=?1,thread_id=?2,reply=?3,error=?4,commands=?5,files=?6,
            finished_at=?7,flow=?8,flow_rev=flow_rev+1
            WHERE id=?9 AND status=?10 AND flow_rev=?11",
            params![
                t.status,
                t.thread_id,
                t.reply,
                t.error,
                t.commands,
                t.files,
                finished,
                data,
                t.id,
                previous,
                old
            ],
        )?;
        ensure!(changed == 1, "任务状态已改变，请刷新后重试");
        Ok(())
    }
    pub fn queued_steps(&self) -> Result<Vec<Task>> {
        let db = self.db.lock().unwrap();
        let mut st = db.prepare("SELECT * FROM tasks WHERE flow IS NOT NULL AND status='queued'")?;
        let rows = st.query_map([], Task::from_row)?;
        Ok(rows.collect::<rusqlite::Result<_>>()?)
    }
    pub fn private_thread(&self, thread: &str, except: &str) -> Result<bool> {
        Ok(self.db.lock().unwrap().query_row(
            "SELECT EXISTS(SELECT 1 FROM tasks WHERE flow IS NOT NULL AND thread_id=?1 AND id!=?2)",
            params![thread, except],
            |r| r.get(0),
        )?)
    }
    pub fn remember_progress(&self, peer: &str, v: &Value) -> Result<()> {
        let Some(id) = v["task_id"].as_str() else { return Ok(()) };
        let Some(revision) = v["revision"].as_u64() else {
            return Ok(());
        };
        let finished = matches!(v["status"].as_str(), Some("done" | "error" | "cancelled"));
        self.db.lock().unwrap().execute(
            "INSERT INTO progress VALUES(?1,?2,?3,?4,?5,?6) ON CONFLICT(peer,task_id)
             DO UPDATE SET snapshot=excluded.snapshot,revision=excluded.revision,updated_at=excluded.updated_at,finished=excluded.finished
             WHERE excluded.revision>=progress.revision AND progress.snapshot!=excluded.snapshot",
            params![peer,id,v.to_string(),revision,now(),finished])?;
        Ok(())
    }
    pub fn progress(&self, pending_only: bool) -> Result<Vec<(String, String, Value)>> {
        let db = self.db.lock().unwrap();
        let mut st = db.prepare(
            "SELECT p.peer,COALESCE(t.preview,''),p.snapshot FROM progress p
            LEFT JOIN outbound_tasks t USING(peer,task_id)
            WHERE (p.revision>0 AND (p.finished=0 OR (?1=0 AND p.updated_at>?2)))
               OR (?1=1 AND p.revision=0 AND p.updated_at>?3)
            ORDER BY p.finished,p.updated_at DESC",
        )?;
        let rows = st.query_map(params![pending_only, now() - 30. * 86400., now() - 86400.], |r| {
            Ok((r.get(0)?, r.get(1)?, r.get::<_, String>(2)?))
        })?;
        let mut items = Vec::new();
        for row in rows {
            let (peer, preview, data) = row?;
            items.push((peer, preview, serde_json::from_str(&data)?));
        }
        Ok(items)
    }
}
