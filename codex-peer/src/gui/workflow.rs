//! 在原对话内跟踪执行进度。发起方只读进度，业务问题一次只能回答一个。
use super::*;
use serde_json::Value;
use std::collections::HashSet;
use std::sync::mpsc;

#[derive(Default)]
pub(super) struct Progress {
    items: Vec<(String, String, Value)>,
    refreshed: Option<Instant>,
    seen: HashSet<String>,
    dialog: Option<(String, String, Value)>,
    answer: String,
    sending: Option<mpsc::Receiver<Result<()>>>,
    error: String,
    local_question: String,
    local_task: String,
    offline: Arc<Mutex<HashSet<String>>>,
}

pub(super) fn watch(engine: &Arc<Engine>, ctx: &egui::Context, offline: Arc<Mutex<HashSet<String>>>) {
    let weak = Arc::downgrade(engine);
    let ctx = ctx.clone();
    let mut notified = HashSet::new();
    std::thread::spawn(move || loop {
        let Some(e) = weak.upgrade() else { break };
        let cfg = e.cfg.read().unwrap().clone();
        let pending = e.store.progress(true).unwrap_or_default();
        let db = e.store.clone();
        drop(e);
        for (peer, _, v) in pending {
            let Some(id) = v["task_id"].as_str() else { continue };
            if !cfg.peers.contains_key(&peer) {
                continue;
            }
            match client::get_task(&cfg, &peer, id) {
                Ok(next) if next["task_id"] == id && next["progress"].is_string() => {
                    offline.lock().unwrap().remove(id);
                    let changed = next != v;
                    if !changed || db.remember_progress(&peer, &next).is_ok() {
                        let question = next["question"]["id"]
                            .as_str()
                            .is_some_and(|s| notified.insert((peer.clone(), s.to_string())));
                        if cfg.desktop_notify && (question || next["status"] != v["status"]) {
                            let title = match next["status"].as_str() {
                                Some("waiting_confirmation") => Some("Codex Peer · 需要你确认业务问题"),
                                Some("done") => Some("Codex Peer · 已交付"),
                                Some("blocked") => Some("Codex Peer · 等待执行方处理"),
                                _ => None,
                            };
                            if let Some(title) = title {
                                crate::executor::send_notification(title, &format!("{peer} · 请打开对话查看"));
                            }
                        }
                        if changed || question {
                            ctx.request_repaint();
                        }
                    }
                }
                Ok(next) if next["task_id"] == id && v["revision"] == 0 => {
                    offline.lock().unwrap().remove(id);
                    if client::finished(&next) {
                        if let Some(tid) = next["thread_id"].as_str().filter(|_| next["status"] == "done") {
                            let _ = db.record_outbound(&peer, id, tid);
                        }
                        let _ = db.stop_pending(&peer, id);
                    }
                }
                _ => {
                    offline.lock().unwrap().insert(id.into());
                }
            }
        }
        std::thread::sleep(Duration::from_secs(3));
    });
}

impl Progress {
    pub(super) fn has_items(&self, peer: &str) -> bool {
        self.items.iter().any(|(name, _, _)| name == peer)
    }
    pub(super) fn offline(&self) -> Arc<Mutex<HashSet<String>>> {
        self.offline.clone()
    }
    pub(super) fn pending(&self) -> usize {
        self.items.iter().filter(|(_, _, v)| v["question"].is_object()).count()
    }
    fn open(&mut self, item: (String, String, Value)) {
        self.seen
            .insert(item.2["question"]["id"].as_str().unwrap_or("").to_string());
        self.dialog = Some(item);
        self.answer.clear();
        self.error.clear();
    }
    pub(super) fn show(&mut self, ui: &mut Ui, peer: &str) {
        let mut open = None;
        for item @ (name, preview, v) in self.items.iter().rev() {
            if name != peer {
                continue;
            }
            let id = v["task_id"].as_str().unwrap_or_default();
            ui.push_id(id, |ui| {
                card(ui, |ui| {
                    ui.horizontal_wrapped(|ui| {
                        let label = v["progress"].as_str().unwrap_or_default();
                        let color = if v["question"].is_object() {
                            GOLD
                        } else if v["status"] == "done" {
                            GREEN
                        } else {
                            TEAL
                        };
                        badge(ui, label, color);
                        muted(
                            ui,
                            format!("{} · {}", name, fmt_time(v["updated_at"].as_f64().unwrap_or_default())),
                        );
                        if self.offline.lock().unwrap().contains(id) {
                            ui.colored_label(GOLD, "连接中断，正在重试");
                        }
                        if ui.link("复制编号").clicked() {
                            copy(ui.ctx(), id)
                        }
                    });
                    ui.add(egui::Label::new(preview).truncate()).on_hover_text(preview);
                    if let Some(q) = v["question"]["text"].as_str() {
                        ui.label(q);
                        if ui.add(primary("回答问题")).clicked() {
                            open = Some(item.clone());
                        }
                    }
                    if let Some(report) = v["reply"].as_str() {
                        ui.collapsing("查看交付结果", |ui| {
                            ui.add(egui::Label::new(report).wrap().selectable(true));
                        });
                    }
                });
            });
        }
        if let Some(item) = open {
            self.open(item);
        }
    }
}
impl App {
    pub(super) fn workflow_tick(&mut self, ctx: &egui::Context) {
        let p = &mut self.progress;
        if let Some(rx) = &p.sending {
            match rx.try_recv() {
                Ok(Ok(())) => {
                    p.dialog = None;
                    p.sending = None;
                    p.refreshed = None;
                }
                Ok(Err(e)) => {
                    p.error = e.to_string();
                    p.sending = None;
                }
                Err(mpsc::TryRecvError::Disconnected) => {
                    p.error = "发送失败，请重试".into();
                    p.sending = None;
                }
                _ => {}
            }
        }
        if p.refreshed.is_none_or(|at| at.elapsed() >= Duration::from_secs(1)) {
            p.refreshed = Some(Instant::now());
            if let Ok(items) = self.store.progress(false) {
                if p.items != items {
                    p.items = items;
                    ctx.request_repaint();
                }
            }
            if p.sending.is_none()
                && p.dialog.as_ref().is_some_and(|(name, _, old)| {
                    !p.items
                        .iter()
                        .any(|(peer, _, v)| peer == name && v["question"]["id"] == old["question"]["id"])
                })
            {
                p.dialog = None;
            }
        }
        if self.engine.approvals.front().is_some() {
            return;
        }
        if p.dialog.is_none() {
            if let Some(item) = p
                .items
                .iter()
                .find(|(_, _, v)| v["question"]["id"].as_str().is_some_and(|id| !p.seen.contains(id)))
                .cloned()
            {
                p.open(item);
            }
        }
        let Some((name, preview, v)) = &p.dialog else { return };
        let q = &v["question"];
        let qid = q["id"].as_str().unwrap_or_default();
        let mut later = false;
        let mut submit = false;
        egui::Modal::new(egui::Id::new(("business", qid)))
            .frame(Frame::NONE.fill(Color32::WHITE).corner_radius(16.).inner_margin(18.))
            .show(ctx, |ui| {
                ui.set_width(440.);
                ui.spacing_mut().item_spacing.y = 10.;
                ui.horizontal(|ui| {
                    title(ui, "业务确认");
                    badge(ui, name, TEAL);
                    muted(ui, "仅确认需求，不授予本机权限");
                });
                ui.add(egui::Label::new(preview).truncate()).on_hover_text(preview);
                ScrollArea::vertical()
                    .max_height((ctx.screen_rect().height() - 238.).max(120.))
                    .show(ui, |ui| {
                        ui.add(egui::Label::new(RichText::new(q["text"].as_str().unwrap_or_default()).strong()).wrap());
                        let options = q["options"].as_array().map(Vec::as_slice).unwrap_or_default();
                        ui.add_enabled_ui(p.sending.is_none(), |ui| {
                            if options.is_empty() {
                                ui.add(
                                    TextEdit::multiline(&mut p.answer)
                                        .desired_width(f32::INFINITY)
                                        .desired_rows(3)
                                        .hint_text("填写业务决定"),
                                );
                            } else {
                                for choice in options.iter().filter_map(Value::as_str) {
                                    ui.radio_value(&mut p.answer, choice.to_owned(), choice);
                                }
                            }
                        });
                        if !p.error.is_empty() {
                            ui.colored_label(RED, &p.error);
                        }
                    });
                ui.horizontal(|ui| {
                    later = ui
                        .add_enabled(p.sending.is_none(), egui::Button::new("稍后在对话中处理"))
                        .clicked();
                    right(ui, |ui| {
                        submit = ui
                            .add_enabled(
                                p.sending.is_none() && !p.answer.trim().is_empty(),
                                primary("确认并继续"),
                            )
                            .clicked();
                    });
                });
            });
        if submit {
            let (tx, rx) = mpsc::channel();
            p.sending = Some(rx);
            let (peer, id, qid, revision, answer) = (
                name.clone(),
                v["task_id"].as_str().unwrap_or_default().to_owned(),
                qid.to_owned(),
                v["revision"].as_u64().unwrap_or_default(),
                p.answer.clone(),
            );
            let cfg = self.cfg.read().unwrap().clone();
            let store = self.store.clone();
            let ctx = ctx.clone();
            std::thread::spawn(move || {
                let _ = tx.send(client::answer(&cfg, &store, &peer, &id, &qid, revision, &answer).map(|_| ()));
                ctx.request_repaint();
            });
        }
        if later {
            p.dialog = None;
        }
    }

    pub(super) fn execution_details(&mut self, ui: &mut Ui, t: &Task) {
        let Some(f) = &t.flow else { return };
        ui.separator();
        ui.horizontal_wrapped(|ui| {
            title(ui, "执行进度");
            badge(ui, f.public(t)["progress"].as_str().unwrap_or_default(), TEAL);
            muted(ui, format!("{} 轮 · {}", f.turns, fmt_time(f.updated)));
        });
        if !f.plan.is_empty() && !t.is_finished() {
            ui.collapsing("执行方当前安排", |ui| {
                ui.add(egui::Label::new(&f.plan).wrap().selectable(true));
            });
        }
        if let Some(q) = &f.question {
            ui.label(&q.text);
        }
        if t.status == "blocked" && self.server.is_some() {
            if self.progress.local_task != t.id {
                self.progress.local_task = t.id.clone();
                self.progress.local_question.clear();
            }
            ui.add(
                TextEdit::multiline(&mut self.progress.local_question)
                    .desired_width(f32::INFINITY)
                    .desired_rows(2)
                    .hint_text("如需发起人决定业务问题，在此填写"),
            );
            ui.horizontal_wrapped(|ui| {
                let ask = ui
                    .add_enabled(
                        !self.progress.local_question.trim().is_empty(),
                        egui::Button::new("询问发起人"),
                    )
                    .clicked();
                if ask || ui.add(primary("已核对，继续执行")).clicked() {
                    match self
                        .engine
                        .continue_local(&t.id, ask.then(|| self.progress.local_question.clone()))
                    {
                        Ok(_) => {
                            self.progress.local_question.clear();
                            self.tasks_at = Instant::now() - Duration::from_secs(2);
                        }
                        Err(e) => self.notify(e.to_string(), false),
                    }
                }
            });
        }
        ui.collapsing("本机执行记录与验证依据", |ui| {
            for event in &f.history {
                muted(ui, format!("{} · {}", fmt_time(event.at), event.stage));
                ui.add(egui::Label::new(&event.note).wrap().selectable(true));
            }
        });
    }
}
