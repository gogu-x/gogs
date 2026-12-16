use super::*;
use crate::{executor::TurnResult, workflow::Flow};
use anyhow::{ensure, Context};
use serde_json::Value;

fn append(target: &mut Option<String>, lines: &[String]) {
    if !lines.is_empty() {
        let all = target.get_or_insert_with(String::new);
        if !all.is_empty() {
            all.push('\n');
        }
        all.push_str(&lines.join("\n"));
    }
}
impl Engine {
    pub(super) fn begin_flow(&self, mut t: Task, r: TurnResult, flow: Flow) {
        // 从普通对话转入开发时，原会话已对外可见，另开执行端私有会话。
        t.thread_id = if t.thread_id.is_none()
            && !r.thread_id.is_empty()
            && self.store.get_thread(&r.thread_id).is_ok_and(|x| x.is_none())
            && self.store.private_thread(&r.thread_id, "").is_ok_and(|x| !x)
        {
            Some(r.thread_id)
        } else {
            None
        };
        t.flow = Some(flow);
        t.status = "queued".into();
        append(&mut t.commands, &r.commands);
        append(&mut t.files, &r.files);
        if self.store.save_step(&mut t, "running").is_ok() {
            self.run_flow(t);
        }
    }

    pub(super) fn resume_flow(self: &Arc<Self>, task: Task) {
        let me = self.clone();
        let cwd = PathBuf::from(&task.cwd);
        let identity = task.flow.as_ref().unwrap().identity.clone();
        std::thread::spawn(move || me.run_task(task, cwd, identity));
    }

    pub fn answer_question(
        self: &Arc<Self>,
        peer: &str,
        id: &str,
        qid: &str,
        revision: u64,
        answer: &str,
    ) -> Result<Value, ApiError> {
        let mut t = self.task_for_peer(peer, id)?;
        let f = t
            .flow
            .as_mut()
            .filter(|f| f.revision == revision && t.status == "waiting_confirmation")
            .ok_or_else(|| ApiError(409, "没有匹配的待确认问题，或已回答".into()))?;
        f.answer(qid, answer).map_err(|e| ApiError(409, e.to_string()))?;
        t.status = "queued".into();
        self.store
            .save_step(&mut t, "waiting_confirmation")
            .map_err(|_| ApiError(409, "问题已处理，请刷新".into()))?;
        let view = t.flow.as_ref().unwrap().public(&t);
        self.resume_flow(t);
        Ok(view)
    }

    // 只供执行方界面调用，不注册为远程接口。
    pub fn continue_local(self: &Arc<Self>, id: &str, question: Option<String>) -> Result<()> {
        let mut t = self.store.get_task(id)?.context("任务不存在")?;
        ensure!(t.status == "blocked", "任务状态已改变");
        let f = t.flow.as_mut().context("不是待处理的执行任务")?;
        if let Some(text) = question {
            f.ask(text, vec![])?;
            t.status = "waiting_confirmation".into();
        } else {
            f.log("执行方已核对工作区，继续任务");
            t.error = None;
            t.status = "queued".into();
        }
        self.store.save_step(&mut t, "blocked")?;
        if t.status == "queued" {
            self.resume_flow(t);
        }
        Ok(())
    }

    fn run_phase(&self, t: &Task) -> Result<TurnResult> {
        self.reload_if_changed();
        let cfg = self.cfg.read().unwrap().clone();
        let flow = t.flow.as_ref().unwrap();
        let peer = cfg.peers.get(&t.peer).context("同事已移除")?;
        ensure!(
            !flow.identity.is_empty() && peer.inbound_token_sha256 == flow.identity,
            "同事授权已变更"
        );
        ensure!(t.sandbox != "workspace-write" || peer.allow_write, "写权限已取消");
        ensure!(flow.turns < cfg.max_turns_per_thread, "已达到会话轮数上限");
        let cwd = cfg.resolve_cwd(Some(&t.cwd))?;
        ensure!(cwd == PathBuf::from(&t.cwd), "执行目录已变化");
        if let Some(tid) = &t.thread_id {
            ensure!(
                self.store.get_thread(tid)?.is_none() && !self.store.private_thread(tid, &t.id)?,
                "会话归属冲突"
            );
        }
        let turn = crate::approval::Turn::new(
            self.approvals.clone(),
            self.store.clone(),
            self.cfg.clone(),
            t,
            flow.identity.clone(),
        );
        let prompt = crate::skill::prompt(t, cfg.max_turns_per_thread)?;
        let res = self.exec.run_turn(
            &t.id,
            &cfg,
            &t.backend,
            &prompt,
            &cwd,
            &t.sandbox,
            t.thread_id.as_deref(),
            Duration::from_secs(cfg.turn_timeout_sec.max(10)),
            Some(turn.clone()),
        );
        turn.stop();
        let r = res?;
        ensure!(
            !r.thread_id.is_empty()
                && t.thread_id.as_ref().is_none_or(|id| id == &r.thread_id)
                && self.store.get_thread(&r.thread_id)?.is_none()
                && !self.store.private_thread(&r.thread_id, &t.id)?,
            "后端没有恢复原执行会话"
        );
        Ok(r)
    }

    pub(super) fn run_flow(&self, mut t: Task) {
        loop {
            let max = self.cfg.read().unwrap().max_concurrency;
            self.sem.acquire(max);
            t.status = "running".into();
            if self.store.save_step(&mut t, "queued").is_err() {
                self.sem.release();
                return;
            }
            let result = self.run_phase(&t);
            self.sem.release();
            let f = t.flow.as_mut().unwrap();
            t.error = None;
            let step = result.and_then(|r| {
                t.thread_id = Some(r.thread_id.clone());
                f.turns += 1;
                append(&mut t.commands, &r.commands);
                append(&mut t.files, &r.files);
                f.advance(&r)
            });
            match step {
                Ok((status, reply)) => {
                    t.status = status.into();
                    t.reply = reply;
                }
                Err(err) => {
                    t.status = "blocked".into();
                    t.error = Some(err.to_string());
                    f.log(format!("暂停 · {err}"));
                }
            }
            if self.store.save_step(&mut t, "running").is_err() {
                return;
            }
            if t.status != "queued" {
                if self.cfg.read().unwrap().desktop_notify {
                    let label = match t.status.as_str() {
                        "waiting_confirmation" => "等待发起人确认",
                        "done" => "已完成并交付",
                        _ => "需要本机处理",
                    };
                    crate::executor::send_notification("Codex Peer · 执行进度", &format!("{} · {label}", t.peer));
                }
                return;
            }
        }
    }
}

#[cfg(test)]
mod tests;
