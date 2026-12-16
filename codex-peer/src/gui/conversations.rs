use super::*;

impl App {
    pub(super) fn ui_requests(&mut self, ui: &mut Ui) {
        let q = self.filter.trim().to_lowercase();
        let rows: Vec<_> = self
            .tasks
            .iter()
            .filter(|t| q.is_empty() || [&t.peer, &t.cwd, &t.message].iter().any(|s| s.to_lowercase().contains(&q)))
            .collect();
        if rows.is_empty() {
            card(ui, |ui| muted(ui, if q.is_empty() { "还没有收到请求。" } else { "最近 100 条请求中没有匹配项。" }));
            return;
        }
        let width = (ui.available_width() * 0.36).clamp(216., 380.);
        egui::SidePanel::left("requests")
            .frame(Frame::NONE.outer_margin(egui::Margin { right: 12, ..Default::default() }))
            .resizable(false)
            .exact_width(width)
            .show_separator_line(false)
            .show_inside(ui, |ui| {
                ScrollArea::vertical()
                    .scroll_bar_visibility(egui::scroll_area::ScrollBarVisibility::VisibleWhenNeeded)
                    .id_salt("rows")
                    .show(ui, |ui| {
                        ui.spacing_mut().item_spacing.y = 9.;
                        ui.set_clip_rect(ui.clip_rect().expand(1.));
                        for t in &rows {
                            let current = self.selected.as_ref().map_or(t.id == rows[0].id, |s| s == &t.id);
                            let frame = Frame::NONE
                                .fill(if current { SOFT } else { Color32::WHITE })
                                .stroke((1., if current { ACCENT } else { LINE }))
                                .corner_radius(9.)
                                .inner_margin(12.);
                            let r = frame.show(ui, |ui| {
                                ui.set_width(ui.available_width());
                                ui.spacing_mut().item_spacing.y = 4.;
                                ui.horizontal(|ui| {
                                    short(ui, &t.peer, ui.available_width() - 76.);
                                    right(ui, |ui| status(ui, t));
                                });
                                let preview = t.message.chars().take(90).collect::<String>().replace('\n', " ");
                                ui.add(egui::Label::new(preview).truncate().selectable(false));
                                muted(ui, format!("{}   ·   {}", backend(&t.backend), fmt_time(t.created_at)));
                            });
                            if r.response
                                .interact(egui::Sense::click())
                                .on_hover_cursor(egui::CursorIcon::PointingHand)
                                .clicked()
                            {
                                self.selected = Some(t.id.clone());
                            }
                        }
                    });
            });
        let t = rows.iter().copied().find(|t| Some(&t.id) == self.selected.as_ref()).unwrap_or(rows[0]).clone();
        self.selected = Some(t.id.clone());
        ScrollArea::vertical().id_salt(("detail", &t.id)).auto_shrink([false, false]).show(ui, |ui| {
            card(ui, |ui| {
                ui.horizontal_wrapped(|ui| {
                    title(ui, &t.peer);
                    status(ui, &t);
                    badge(ui, backend(&t.backend), TEAL);
                    let writable = t.sandbox == "workspace-write";
                    badge(ui, if writable { "可写" } else { "只读" }, if writable { GOLD } else { MUTED });
                });
                ui.add(egui::Label::new(RichText::new(&t.cwd).monospace()).wrap());
                if let Some(id) = &t.thread_id {
                    muted(ui, format!("会话  {id}"));
                }
                ui.horizontal_wrapped(|ui| {
                    if !t.is_finished() && ui.button(RichText::new("取消任务").color(RED)).clicked() {
                        self.engine.cancel(&t.id);
                    }
                    if let Some(tid) = &t.thread_id {
                        let cfg = self.cfg.read().unwrap().clone();
                        if ui.button(if t.backend == "codex" { "在 Codex 中打开" } else { "在终端打开" }).clicked()
                        {
                            match crate::executor::open_session(&t.backend, &t.cwd, tid, &cfg) {
                                Ok(m) => self.notify(m, true),
                                Err(e) => self.notify(e.to_string(), false),
                            }
                        }
                        if ui.button("复制续聊命令").clicked() {
                            copy(ui.ctx(), &crate::executor::resume_command_hint(&t.backend, &t.cwd, tid, &cfg));
                            self.notify("续聊命令已复制", true);
                        }
                    }
                });
                ui.separator();
                title(ui, "请求内容");
                ui.add(egui::Label::new(&t.message).wrap().selectable(true));
                self.execution_details(ui,&t);
                if let Some(reply) = &t.reply {
                    ui.separator();
                    title(ui, "本机回复");
                    ui.add(egui::Label::new(reply).wrap().selectable(true));
                }
                if let Some(e) = &t.error {
                    ui.colored_label(RED, e);
                }
                if let Ok(entries) = self.store.approval_log(&t.id) {
                    if !entries.is_empty() {
                        ui.collapsing(format!("本机审批记录 · {}", entries.len()), |ui| {
                            for (time, kind, decision) in entries {
                                ui.label(format!("{}   {kind} · {decision}", fmt_time(time)));
                            }
                        });
                    }
                }
                if let Some(commands) = &t.commands {
                    ui.collapsing("执行过的命令", |ui| {
                        ui.add(egui::Label::new(RichText::new(commands).monospace()).wrap().selectable(true));
                    });
                }
                if let Some(files) = &t.files {
                    ui.collapsing("改动的文件", |ui| ui.label(files));
                }
            });
        });
    }

    pub(super) fn reset_chat(&mut self) {
        self.chat_thread.clear();
        self.chat_thread_out.lock().unwrap().take();
        self.chat_log.lock().unwrap().clear();
        self.chat_write = false;
    }
    pub(super) fn choose_peer(&mut self, name: &str) {
        if name != self.chat_peer {
            self.reset_chat();
            self.chat_peer = name.into();
            self.chat_input.clear();
            self.chat_backend.clear();
            self.chat_cwd.clear();
        }
    }
    pub(super) fn ui_chat(&mut self, ui: &mut Ui) {
        let cfg = self.cfg.read().unwrap().clone();
        let busy = self.chat_busy.load(Ordering::SeqCst);
        if let Some(t) = self.chat_thread_out.lock().unwrap().take() {
            self.chat_thread = t;
        }
        let names: Vec<_> = cfg.peers.iter().filter(|(_, p)| !p.outbound_token.is_empty()).map(|(n, _)| n).collect();
        if names.is_empty() {
            card(ui, |ui| {
                title(ui, "还没有可用的连接");
                muted(ui, "导入同事的邀请码，或点击「添加自己」后开始对话。");
                if ui.add(primary("管理同事")).clicked() {
                    self.tab = Tab::Peers;
                }
            });
            return;
        }
        if !names.contains(&&self.chat_peer) && !busy {
            self.choose_peer(names[0]);
        }
        card(ui, |ui| {
            ui.add_enabled_ui(!busy, |ui| {
                ui.horizontal_wrapped(|ui| {
                    muted(ui, "发送给");
                    egui::ComboBox::from_id_salt("peer").selected_text(&self.chat_peer).width(145.).truncate().show_ui(
                        ui,
                        |ui| {
                            for n in names {
                                if ui.selectable_label(&self.chat_peer == n, n).clicked() {
                                    self.choose_peer(n);
                                }
                            }
                        },
                    );
                    if let Some(p) = cfg.peers.get(&self.chat_peer) {
                        if self.chat_peer == cfg.name && cfg.has_local_peer() {
                            badge(ui, "本机", TEAL);
                        }
                        short(ui, &p.url, ui.available_width().min(320.));
                    }
                });
                ui.horizontal(|ui| {
                    muted(ui, "会话 ID");
                    if ui
                        .add(
                            TextEdit::singleline(&mut self.chat_thread)
                                .margin(vec2(8., 6.))
                                .hint_text("留空新建，粘贴 ID 可续聊")
                                .desired_width(ui.available_width() - 156.),
                        )
                        .changed()
                    {
                        self.chat_log.lock().unwrap().clear();
                        self.chat_write = false;
                    }
                    ui.checkbox(&mut self.chat_write, "请求写权限").on_hover_text("需要实际修改文件时勾选，仍需对方授权。");
                });
                if self.chat_thread.trim().is_empty() {
                    ui.horizontal(|ui| {
                        muted(ui, "后端");
                        backend_select(ui, &mut self.chat_backend, true);
                        muted(ui, "目录");
                        ui.add(
                            TextEdit::singleline(&mut self.chat_cwd)
                                .margin(vec2(8., 6.))
                                .hint_text("留空使用对方默认目录")
                                .desired_width(ui.available_width() - 24.),
                        );
                    });
                } else {
                    muted(ui, "续聊沿用原会话的后端和目录，权限请以对方返回的状态为准。");
                }
            });
        });
        egui::TopBottomPanel::bottom("composer")
            .resizable(false)
            .show_separator_line(false)
            .frame(Frame::NONE.inner_margin(egui::Margin { top: 8, ..Default::default() }))
            .show_inside(ui, |ui| {
                ui.set_clip_rect(ui.clip_rect().expand(1.));
                card(ui, |ui| {
                    ui.horizontal(|ui| {
                        let mut key = false;
                        let w = ui.available_width() - 110.;
                        ScrollArea::vertical().id_salt("draft").max_height(88.).show(ui, |ui| {
                            let r = ui.add_enabled(
                                !busy,
                                TextEdit::multiline(&mut self.chat_input)
                                    .frame(false)
                                    .hint_text("输入消息，Ctrl + Enter 发送")
                                    .desired_rows(2)
                                    .desired_width(w),
                            );
                            key = r.has_focus() && ui.input(|i| i.key_pressed(egui::Key::Enter) && i.modifiers.command);
                        });
                        let ready = !busy && !self.chat_input.trim().is_empty();
                        let send = ui.add_enabled(ready, primary(if busy { "等待中" } else { "发送" })).clicked();
                        if ready && (send || key) {
                            self.send_chat(ui.ctx(), cfg.clone());
                        }
                    });
                });
            });
        ScrollArea::vertical().id_salt("chat_log").stick_to_bottom(true).auto_shrink([false, false]).show(ui, |ui| {
            let log = self.chat_log.lock().unwrap();
            if log.is_empty() && !self.progress.has_items(&self.chat_peer) {
                ui.vertical_centered(|ui| {
                    ui.add_space((ui.available_height() * 0.33).max(0.));
                    title(ui, "开始对话");
                    muted(ui, "执行方 AI 会按需求和本机技能自行安排工作。");
                });
            }
            for line in log.iter() {
                let own = line.who == "我";
                Frame::NONE.fill(if own { SOFT } else { Color32::WHITE }).corner_radius(10.).inner_margin(14.).show(
                    ui,
                    |ui| {
                        ui.set_width(ui.available_width());
                        ui.spacing_mut().item_spacing.y = 6.;
                        ui.colored_label(if own { TEAL } else { GREEN }, &line.who);
                        ui.add(egui::Label::new(&line.text).wrap().selectable(true));
                    },
                );
            }
            self.progress.show(ui,&self.chat_peer);
            if busy {
                ui.horizontal(|ui| {
                    ui.spinner();
                    muted(ui, if self.chat_approval.load(Ordering::SeqCst) {
                        "等待执行方在本机审批权限…"
                    } else { "正在等待回复…" });
                });
            }
        });
    }
    fn send_chat(&mut self, ctx: &egui::Context, cfg: Config) {
        let msg = std::mem::take(&mut self.chat_input).trim().to_string();
        let peer = self.chat_peer.clone();
        let backend = self.chat_backend.clone();
        let thread = self.chat_thread.trim().to_string();
        let cwd = self.chat_cwd.trim().to_string();
        let write = std::mem::take(&mut self.chat_write);
        let approval = self.chat_approval.clone();
        approval.store(false, Ordering::SeqCst);
        let log = self.chat_log.clone();
        let tout = self.chat_thread_out.clone();
        let busy = self.chat_busy.clone();
        let store = self.store.clone();
        let ctx = ctx.clone();
        log.lock().unwrap().push(ChatLine { who: "我".into(), text: msg.clone() });
        busy.store(true, Ordering::SeqCst);
        std::thread::spawn(move || {
            let res = client::ask_cancellable(
                &cfg,
                Some(&store),
                AskArgs {
                    peer: &peer,
                    message: &msg,
                    thread_id: Some(&thread).filter(|t| !t.is_empty()).map(|s| s.as_str()),
                    cwd: Some(&cwd).filter(|c| !c.is_empty()).map(|s| s.as_str()),
                    backend: Some(&backend).filter(|b| !b.is_empty()).map(|s| s.as_str()),
                    write,
                    wait: Duration::from_secs(cfg.turn_timeout_sec + 60),
                },
                None, |_| {}, Some(&approval),
            );
            let mut who = peer.clone();
            let text = match res {
                Ok(v) => {
                    if v["progress"].is_string(){
                        log.lock().unwrap().push(ChatLine{who,text:"执行方已接手，进度和业务确认在本对话中更新。".into()});
                        busy.store(false,Ordering::SeqCst);
                        ctx.request_repaint();
                        return;
                    }
                    let actual_backend = super::backend(v["backend"].as_str().unwrap_or(&backend));
                    let dir = v["cwd"].as_str().unwrap_or("默认目录");
                    let mode = match v["sandbox"].as_str() {
                        Some("workspace-write") => "可写",
                        Some("read-only") => "只读",
                        _ => "权限未知",
                    };
                    who = format!("{peer}  ·  {actual_backend}  ·  {dir}  ·  {mode}");
                    if let Some(t) = v["thread_id"].as_str() {
                        *tout.lock().unwrap() = Some(t.to_string());
                    }
                    match v["status"].as_str() {
                        Some("done") => v["reply"].as_str().unwrap_or("").to_string(),
                        Some("waiting_approval") => format!("等待执行方审批，任务 ID {}", v["task_id"]),
                        Some(s) => format!("[{s}] {}", v["error"].as_str().unwrap_or("")),
                        None => v.to_string(),
                    }
                }
                Err(e) => format!("[错误] {e}"),
            };
            log.lock().unwrap().push(ChatLine { who, text });
            busy.store(false, Ordering::SeqCst);
            ctx.request_repaint();
        });
    }
}
