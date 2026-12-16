use super::*;

fn field(ui: &mut Ui, key: &str, text: &mut String, hint: &str) -> bool {
    ui.horizontal(|ui| {
        short(ui, key, 146.);
        ui.add(
            TextEdit::singleline(text).desired_width(ui.available_width() - 16.).hint_text(hint).margin(vec2(8., 6.)),
        )
        .changed()
    })
    .inner
}
impl App {
    pub(super) fn restore_settings(&mut self) {
        self.save_state = SaveState::Idle;
        let c = self.cfg.read().unwrap().clone();
        self.dirs_text = c.allowed_dirs.join("\n");
        self.extra_text = c.codex_extra_args.join(" ");
        self.claude_extra_text = c.claude_extra_args.join(" ");
        self.agy_extra_text = c.agy_extra_args.join(" ");
        self.kiro_extra_text = c.kiro_extra_args.join(" ");
        self.edit = c;
    }
    pub(super) fn ui_settings(&mut self, ui: &mut Ui) {
        segments(
            ui,
            &mut self.settings_page,
            &[("连接与目录", Tab::Peers), ("执行后端", Tab::Overview), ("任务与通知", Tab::Requests)],
        );
        let mut changed = false;
        let c = &mut self.edit;
        match self.settings_page {
            0 => {
                card(ui, |ui| {
                    title(ui, "本机连接");
                    muted(ui, config::NAME_RULE);
                    changed |= field(ui, "本机名", &mut c.name, "例如 张三 或 张三-PC");
                    changed |= field(ui, "职位", &mut c.position, "选填，同事可见，例如后端、前端、测试、策划");
                    changed |= field(ui, "监听地址", &mut c.listen, "IP:端口");
                    let url = c.advertised_url();
                    changed |= field(ui, "对外地址", &mut c.public_url, &url);
                    muted(ui, "对外地址用于生成邀请码。监听 127.0.0.1 时，接收服务仅本机可直连。");
                });
                card(ui, |ui| {
                    title(ui, "工作目录");
                    muted(ui, "每行填写一个允许的目录。列表为空时，接收服务会拒绝所有请求。");
                    changed |= ui
                        .add(
                            TextEdit::multiline(&mut self.dirs_text)
                                .desired_width(f32::INFINITY)
                                .desired_rows(4)
                                .margin(vec2(9., 7.))
                                .hint_text("输入目录的完整路径"),
                        )
                        .changed();
                    changed |= field(ui, "默认工作目录", &mut c.default_cwd, "留空使用首个允许目录");
                });
            }
            1 => {
                card(ui, |ui| {
                    ui.horizontal(|ui| {
                        title(ui, "默认接收后端");
                        let previous = c.default_backend.clone();
                        backend_select(ui, &mut c.default_backend, false);
                        changed |= c.default_backend != previous;
                    });
                    muted(ui, "保留默认命令时优先使用本机 CLI。缺少的工具可在「概览 → 执行后端」按需安装。");
                    for (name, cmd, args, hint) in [
                        ("Codex", &mut c.codex_bin, &mut self.extra_text, "例如 -m gpt-5"),
                        ("Claude Code", &mut c.claude_bin, &mut self.claude_extra_text, "例如 --model sonnet"),
                        ("Antigravity", &mut c.agy_bin, &mut self.agy_extra_text, "例如 --effort low"),
                        ("Kiro CLI", &mut c.kiro_bin, &mut self.kiro_extra_text, "支持 --model 和 --effort"),
                    ] {
                        ui.separator();
                        changed |= field(ui, name, cmd, "可执行程序名或完整路径");
                        changed |= field(ui, "额外参数", args, hint);
                    }
                });
                card(ui, |ui| {
                    title(ui, "自定义 CLI");
                    muted(ui, "通过标准输入接收消息，支持 {cwd} 和 {sandbox} 占位符。");
                    changed |= field(ui, "新会话命令", &mut c.custom_cmd, "可选");
                    changed |= field(ui, "续聊命令", &mut c.custom_resume_cmd, "可使用 {thread_id} 指定会话");
                });
            }
            _ => {
                card(ui, |ui| {
                    title(ui, "任务限制");
                    egui::Grid::new("limits").num_columns(2).spacing([36., 12.]).show(ui, |ui| {
                        ui.label("同时执行任务数");
                        changed |= ui.add(egui::DragValue::new(&mut c.max_concurrency).range(1..=8)).changed();
                        ui.end_row();
                        ui.label("单轮超时");
                        changed |= ui
                            .add(egui::DragValue::new(&mut c.turn_timeout_sec).range(30..=7200).suffix(" 秒"))
                            .changed();
                        ui.end_row();
                        ui.label("每会话最大轮数");
                        changed |= ui.add(egui::DragValue::new(&mut c.max_turns_per_thread).range(1..=1000)).changed();
                        ui.end_row();
                        ui.label("每位同事每小时请求上限");
                        changed |=
                            ui.add(egui::DragValue::new(&mut c.max_requests_per_hour).range(1..=10000)).changed();
                        ui.end_row();
                        ui.label("MCP 单次最长等待");
                        changed |=
                            ui.add(egui::DragValue::new(&mut c.mcp_wait_sec).range(10..=3600).suffix(" 秒")).changed();
                        ui.end_row();
                    });
                    muted(ui, "超过 MCP 等待时间后，客户端可用任务 ID 继续查询进度。");
                });
                card(ui, |ui| {
                    title(ui, "本机权限审批 · 内置后端");
                    muted(ui, "后端申请额外权限时，勾选的类型弹窗询问，未勾选的直接拒绝。已有权限不变。");
                    let policy = &mut c.approvals;
                    ui.horizontal_wrapped(|ui| {
                        changed |= ui.checkbox(&mut policy.command, "执行命令").changed();
                        changed |= ui.checkbox(&mut policy.read, "读取文件").changed();
                        changed |= ui.checkbox(&mut policy.write, "修改文件").changed();
                        changed |= ui.checkbox(&mut policy.network, "网络访问").changed();
                    });
                    ui.horizontal_wrapped(|ui| {
                        ui.label("审批超时");
                        changed |= ui.add(egui::DragValue::new(&mut policy.timeout_sec).range(1..=600).suffix(" 秒")).changed();
                        changed |= ui.checkbox(&mut policy.pause_timer, "等待审批时暂停单轮计时").changed();
                    });
                    muted(ui, "组合命令和管道可申请审批，识别到删除操作会整条拒绝。文件修改工具仍须双方开启写权限。");
                });
                card(ui, |ui| {
                    title(ui, "通知与窗口");
                    changed |= ui.checkbox(&mut c.desktop_notify, "收到请求、等待审批或处理结束时显示桌面通知").changed();
                    changed |= ui.checkbox(&mut c.auto_open_codex, "收到新 Codex 请求时自动打开桌面端").changed();
                });
            }
        }
        if self.settings_page == 2 {
            card(ui, |ui| {
                title(ui, "执行技能 · peer-work");
                let path = crate::skill::personal();
                if path.exists() {
                    muted(ui, "正在使用个人 SKILL.md。保存修改后，下一轮执行自动读取。");
                    ui.add(egui::Label::new(path.display().to_string()).wrap().selectable(true));
                    if ui.button("复制技能路径").clicked() {
                        copy(ui.ctx(), &path.display().to_string());
                        self.notify("已复制技能路径", true);
                    }
                } else {
                    muted(ui, "使用安装包中的默认技能。创建个人副本后，可自行编辑执行流程，升级时保留。");
                    if ui.button("创建个人副本并复制路径").clicked() {
                        match crate::skill::create_personal() {
                            Ok(()) => {
                                copy(ui.ctx(), &path.display().to_string());
                                self.notify("已创建个人 SKILL.md 并复制路径", true);
                            }
                            Err(e) => self.notify(e.to_string(), false),
                        }
                    }
                }
            });
        }
        if changed {
            self.save_state = SaveState::Modified;
        }
        muted(ui, format!("配置文件  {}", config::config_path().display()));
    }
}

pub(super) enum SaveState {
    Idle,
    Modified,
    Saved,
    Failed(String),
    ServiceError(String),
}

impl App {
    pub(super) fn settings_actions(&mut self, ui: &mut Ui) {
        let button = ui
            .add(primary("保存设置"))
            .on_hover_cursor(egui::CursorIcon::PointingHand)
            .on_hover_text("保存全部设置  Ctrl+S");
        let shortcut = ui.input_mut(|i| i.consume_key(egui::Modifiers::COMMAND, egui::Key::S));
        if button.clicked() || shortcut {
            self.toast = None;
            self.save_state = match self.apply_settings(ui.ctx()) {
                Ok(()) => match &self.server_err {
                    Some(err) => SaveState::ServiceError(err.clone()),
                    None => SaveState::Saved,
                },
                Err(err) => SaveState::Failed(err.to_string()),
            };
            ui.ctx().request_repaint();
        }
        if ui.button("还原").clicked() {
            self.restore_settings();
        }
        let (label, color) = match self.save_state {
            SaveState::Idle => return,
            SaveState::Modified => ("未保存", GOLD),
            SaveState::Saved => ("设置已保存", GREEN),
            SaveState::Failed(_) => ("保存失败", RED),
            SaveState::ServiceError(_) => ("已保存，服务未启动", GOLD),
        };
        badge(ui, label, color);
    }

    pub(super) fn settings_message(&self, ui: &mut Ui) {
        match &self.save_state {
            SaveState::Failed(msg) => {
                ui.colored_label(RED, msg);
            }
            SaveState::ServiceError(msg) => {
                ui.colored_label(GOLD, format!("接收服务启动失败 · {msg}"));
            }
            _ => {}
        }
    }
    fn apply_settings(&mut self, ctx: &egui::Context) -> Result<()> {
        let mut c = self.edit.clone();
        c.name = c.name.trim().to_string();
        c.position = config::normalize_position(&c.position)?;
        c.listen = c.listen.trim().to_string();
        if !config::valid_peer_name(&c.name) {
            anyhow::bail!("「连接与目录」{}", config::NAME_RULE);
        }
        if c.listen.parse::<std::net::SocketAddr>().is_err() {
            anyhow::bail!("请在「连接与目录」检查监听地址，例如 127.0.0.1:8765。");
        }
        c.allowed_dirs = self.dirs_text.lines().map(str::trim).filter(|s| !s.is_empty()).map(String::from).collect();
        for d in &c.allowed_dirs {
            if !config::expand(d).is_dir() {
                anyhow::bail!("「连接与目录」中找不到目录 {d}，请检查路径并确保每行只填一个目录。");
            }
        }
        c.codex_extra_args = self.extra_text.split_whitespace().map(String::from).collect();
        c.claude_extra_args = self.claude_extra_text.split_whitespace().map(String::from).collect();
        c.agy_extra_args = self.agy_extra_text.split_whitespace().map(String::from).collect();
        c.kiro_extra_args = self.kiro_extra_text.split_whitespace().map(String::from).collect();
        crate::kiro::check_args(&c.kiro_extra_args)?;
        let current = self.cfg.read().unwrap();
        c.peers = current.peers.clone();
        c.source_hash = current.source_hash.clone();
        let listen_changed = c.listen != current.listen;
        let name_changed = c.name != current.name;
        let chatting_with_self = current.has_local_peer() && self.chat_peer == current.name;
        let invite_changed = listen_changed || name_changed || c.public_url != current.public_url;
        c.invite_token = current.invite_token.clone();
        c.pending_requests = current.pending_requests.clone();
        c.pending_positions = current.pending_positions.clone();
        if invite_changed {
            c.reset_invite(false);
        }
        if listen_changed || name_changed {
            c.sync_local_peer(&current.name)?;
        }
        drop(current);
        self.persist_config(c.clone())
            .map_err(|err| anyhow::anyhow!("无法写入 {} · {err}", config::config_path().display()))?;
        if invite_changed {
            self.confirm_reset = false;
        }
        if name_changed && chatting_with_self {
            self.chat_peer = c.name.clone();
            self.reset_chat();
        }
        self.edit = c;
        self.tools = None;
        self.probe = None;
        if listen_changed || self.server.is_none() {
            self.start_server();
        }
        if name_changed {
            self.health.lock().unwrap().clear();
            self.check_health(ctx);
        }
        Ok(())
    }
}
