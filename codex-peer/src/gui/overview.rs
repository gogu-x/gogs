use super::*;
use crate::executor::resolve_bin;
use crate::installer::{self, TOOLS};
use codex_cfg::ClientApp;

pub(super) fn is_local(url: &str) -> bool {
    let host = url.split_once("://").map_or(url, |(_, v)| v).split('/').next().unwrap_or("");
    if let Ok(addr) = host.parse::<std::net::SocketAddr>() {
        return addr.ip().is_loopback();
    }
    host.split(':').next().is_some_and(|s| s.eq_ignore_ascii_case("localhost"))
        || host.trim_matches(['[', ']']).parse::<std::net::IpAddr>().is_ok_and(|ip| ip.is_loopback())
}
fn property(ui: &mut Ui, label: &str, value: &str) {
    ui.vertical(|ui| {
        ui.spacing_mut().item_spacing.y = 4.;
        muted(ui, label);
        ui.add(egui::Label::new(RichText::new(value).size(15.).color(INK)).truncate()).on_hover_text(value);
    });
}

const CLIENTS: [ClientApp; 4] = [ClientApp::Codex, ClientApp::Claude, ClientApp::Antigravity, ClientApp::Kiro];

#[derive(Default)]
pub(super) struct Tools {
    installed: [bool; CLIENTS.len()],
    paths: [Option<String>; TOOLS.len()],
    managed: [bool; TOOLS.len()],
    alternate: [bool; TOOLS.len()],
    running: bool,
}
impl App {
    // 后端预热可能持锁，配置解析和命令查找也不应阻塞绘制。
    fn refresh_tools(&mut self, ctx: &egui::Context, cfg: &Config) {
        if let Some(rx) = &self.probe {
            match rx.try_recv() {
                Ok(snapshot) => self.tools = Some(snapshot),
                Err(std::sync::mpsc::TryRecvError::Empty) => return,
                Err(_) => {}
            }
            self.probe = None;
        }
        if self.tools.is_some() && self.probed_at.elapsed() < Duration::from_secs(5) {
            return;
        }
        let (tx, rx) = std::sync::mpsc::channel();
        self.probe = Some(rx);
        self.probed_at = Instant::now();
        let exec = self.engine.exec.clone();
        let bins = [
            (cfg.codex_bin.clone(), "codex"),
            (cfg.claude_bin.clone(), "claude"),
            (cfg.agy_bin.clone(), "agy"),
            (cfg.kiro_bin.clone(), "kiro-cli"),
        ];
        let ctx = ctx.clone();
        std::thread::spawn(move || {
            let paths = bins.map(|(bin, label)| resolve_bin(&bin, label).ok());
            let snapshot = Tools {
                installed: CLIENTS.map(codex_cfg::is_installed),
                managed: std::array::from_fn(|i| paths[i].is_some() && paths[i] == TOOLS[i].path()),
                alternate: std::array::from_fn(|i| {
                    let cmd = TOOLS[i].command();
                    paths[i].is_none() && resolve_bin(cmd, cmd).is_ok()
                }),
                paths: paths.map(|path| path.map(|p| p.display().to_string())),
                running: exec.app_server_running(),
            };
            let _ = tx.send(snapshot);
            ctx.request_repaint();
        });
    }

    fn backend_rows(&mut self, ui: &mut Ui, cfg: &Config) -> Option<(&'static str, bool)> {
        let mut clicked = None;
        let mut selected = None;
        for (i, id) in TOOLS.map(|t| t.id()).into_iter().chain(["custom"]).enumerate() {
            if id == "custom" && cfg.custom_cmd.trim().is_empty() && cfg.default_backend != id {
                continue;
            }
            let active = cfg.default_backend == id;
            let path = if id == "custom" {
                (!cfg.custom_cmd.trim().is_empty()).then_some("已配置自定义命令")
            } else {
                self.tools.as_ref().and_then(|t| t.paths[i].as_deref())
            };
            let path = path.map(str::to_owned);
            let available = path.is_some();
            let job = self.cli_jobs.get(i);
            let alternate = self.tools.as_ref().is_some_and(|t| t.alternate.get(i) == Some(&true));
            let detail = if let Some(j) = job.filter(|j| j.installing()) {
                j.progress.as_str()
            } else if let Some(error) = job.and_then(|j| j.error.as_deref()) {
                error
            } else if let Some(path) = path.as_deref() {
                path
            } else if self.tools.is_none() {
                "正在检测命令…"
            } else if alternate {
                "指定路径无效，已找到默认命令"
            } else if id != "custom" && installer::SUPPORTED {
                "未安装，点击安装后从官方下载"
            } else {
                "未找到命令，请检查执行后端设置"
            }
            .to_owned();
            ui.push_id(id, |ui| {
                ui.style_mut().interaction.selectable_labels = false;
                let running = id == "codex" && self.tools.as_ref().is_some_and(|t| t.running);
                let icon = RowIcon::Backend { index: i, available, running };
                let tool = TOOLS.get(i).copied();
                let installing = self.cli_jobs.get(i).is_some_and(|job| job.installing());
                // 行先响应，内部的模型选择、登录、复制等控件优先接收点击。
                let row = ui.scope_builder(egui::UiBuilder::new().sense(egui::Sense::click()), |ui| {
                    row_frame(ui, active, backend(id), icon, |ui| {
                        backend_text(ui, backend(id), &detail, |ui| {
                            if let (Some(tool), Some(path), false) = (tool, path.as_deref(), installing) {
                                self.model_picker(ui, cfg, i, tool, path);
                            }
                        });
                        right(ui, |ui| {
                            let Some(tool) = tool else { return };
                            if installing {
                                ui.spinner();
                            } else if let Some(path) = path.as_deref() {
                                if copy_button(ui, path).clicked() {
                                    self.notify("命令路径已复制", true);
                                }
                                if tool == installer::Tool::Kiro || self.tools.as_ref().is_some_and(|t| t.managed[i]) {
                                    self.cli_jobs[i].login_button(ui, tool, path);
                                }
                            } else if alternate {
                                if ui.button("使用默认命令").clicked() {
                                    self.use_default_command(cfg, tool);
                                }
                            } else if self.tools.is_some() && installer::SUPPORTED {
                                let button = ui.button("安装").on_hover_text(format!(
                                    "下载并校验 {} CLI，安装到当前用户目录", backend(id)
                                ));
                                if button.clicked() {
                                    self.cli_jobs[i].start(tool, ui.ctx());
                                }
                            }
                        });
                    });
                }).response;
                if row.clicked_by(egui::PointerButton::Primary) {
                    clicked = Some(id);
                    // egui 对不同控件间的快速点击也会计为双击。
                    if (row.double_clicked() || row.triple_clicked()) && self.last_backend_click == Some(id) {
                        selected = Some((id, available));
                        clicked = None;
                    }
                }
            });
        }
        if ui.input(|i| i.pointer.primary_clicked()) {
            self.last_backend_click = clicked;
        }
        selected
    }

    fn switch_backend(&mut self, cfg: &Config, id: &str, available: bool) {
        let name = backend(id);
        if cfg.default_backend == id {
            self.notify(format!("{name} 已选中"), true);
        } else if !available {
            self.notify(
                if self.tools.is_none() {
                    "正在检测命令，请稍后再试".to_owned()
                } else {
                    format!("{name} 不可用，请检查命令路径后重新检测")
                },
                false,
            );
        } else {
            // 只保存运行中配置的默认后端，保留设置页的其他草稿。
            let mut next = cfg.clone();
            next.default_backend = id.to_owned();
            if self.save_cfg(next) {
                self.edit.default_backend = id.to_owned();
                self.notify(format!("已切换到 {name}，新会话生效"), true);
            }
        }
    }

    pub(super) fn ui_overview(&mut self, ui: &mut Ui) {
        let cfg = self.cfg.read().unwrap().clone();
        self.refresh_tools(ui.ctx(), &cfg);
        ui.horizontal(|ui| {
            segments(
                ui,
                &mut self.overview_page,
                &[
                    ("执行后端", Tab::Overview),
                    ("MCP 客户端", Tab::Peers),
                    ("接收服务", Tab::Settings),
                    ("最近请求", Tab::Requests),
                ],
            );
            right(ui, |ui| match self.overview_page {
                0 => {
                    if icon_button(ui, Tab::Settings, "配置执行后端").clicked() {
                        self.settings_page = 1;
                        self.tab = Tab::Settings;
                    }
                    if ui.button("重新检测").clicked() {
                        self.model_lists = Default::default();
                        self.tools = None;
                        self.probe = None;
                    }
                }
                1 => {
                    if ui.button("复制 MCP 配置").clicked() {
                        copy(ui.ctx(), &codex_cfg::generic_mcp_json());
                        self.notify("MCP 配置已复制", true);
                    }
                }
                2 => {
                    if icon_button(ui, Tab::Settings, "编辑连接与目录").clicked() {
                        self.settings_page = 0;
                        self.tab = Tab::Settings;
                    }
                }
                _ => {
                    if ui.link("查看全部").clicked() {
                        self.filter.clear();
                        self.tab = Tab::Requests;
                    }
                }
            });
        });
        ui.add_space(2.);
        match self.overview_page {
            0 => {
                if let Some((id, available)) = self.backend_rows(ui, &cfg) {
                    self.switch_backend(&cfg, id, available);
                }
                muted(ui, "双击切换执行后端。每个工具单独保存模型选择，续聊沿用原后端。");
                if installer::SUPPORTED {
                    muted(ui, "按需安装所选 CLI，已有本机命令优先。首次使用请登录，无需重启。");
                }
                return;
            }
            1 => {
                for (i, app) in CLIENTS.into_iter().enumerate() {
                    let installed = self.tools.as_ref().is_some_and(|t| t.installed[i]);
                    let path = app.config_path().display().to_string();
                    list_row(ui, installed, app.label(), &path, RowIcon::Tool(i), |ui| {
                        if copy_button(ui, &path).clicked() {
                            self.notify("配置路径已复制", true);
                        }
                        if self.tools.is_none() {
                            ui.spinner();
                        } else if installed {
                            indicator(ui, "已注册", TEAL);
                        } else if ui.button("注册").clicked() {
                            match codex_cfg::install(app, cfg.mcp_wait_sec) {
                                Ok(m) => {
                                    self.tools = None;
                                    self.notify(m, true);
                                }
                                Err(e) => self.notify(e.to_string(), false),
                            }
                        }
                    });
                }
                return;
            }
            3 => {
                if self.tasks.is_empty() {
                    muted(ui, "还没有收到请求。可以在「同事」里点击「添加自己」，发起一次测试对话。");
                }
                for t in self.tasks.iter().take(3) {
                    let detail = t.message.chars().take(110).collect::<String>().replace('\n', " ");
                    list_row(ui, false, &t.peer, &detail, RowIcon::Request, |ui| {
                        if ui.button("查看").clicked() {
                            self.selected = Some(t.id.clone());
                            self.filter.clear();
                            self.tab = Tab::Requests;
                        }
                        status(ui, t);
                        muted(ui, fmt_time(t.created_at));
                    });
                }
                return;
            }
            _ => {}
        }

        let url = cfg.advertised_url();
        card(ui, |ui| {
            ui.horizontal(|ui| {
                title(ui, "接收服务");
                muted(ui, server::VERSION);
                match (&self.server, &self.server_err) {
                    (Some(_), _) => badge(ui, "运行中", GREEN),
                    (_, Some(_)) => badge(ui, "启动失败", RED),
                    _ => badge(ui, "已停止", MUTED),
                };
                if is_local(&cfg.listen) {
                    badge(ui, "仅本机", TEAL);
                }
                right(ui, |ui| {
                    if self.server.is_some() {
                        if ui.button("重启").clicked() {
                            self.start_server();
                        }
                        if ui.button("停止").clicked() {
                            self.stop_server();
                        }
                    } else if ui.add(primary("启动服务")).clicked() {
                        self.start_server();
                    }
                });
            });
            if let Some(err) = &self.server_err {
                ui.colored_label(RED, err);
            }
            ui.separator();
            ui.columns(3, |col| {
                property(&mut col[0], "本机名称", &cfg.name);
                property(&mut col[1], "监听地址", self.server.as_ref().map_or(&cfg.listen, |h| &h.addr));
                property(&mut col[2], "默认接收后端", backend(&cfg.default_backend));
            });

            ui.horizontal(|ui| {
                muted(ui, "允许目录");
                let dirs = if cfg.allowed_dirs.is_empty() {
                    "尚未设置，所有请求都会被拒绝".to_string()
                } else {
                    cfg.allowed_dirs.join("  ·  ")
                };
                short(ui, &dirs, ui.available_width() - 88.);
                right(ui, |ui| {
                    if ui.link("修改目录").clicked() {
                        self.settings_page = 0;
                        self.tab = Tab::Settings;
                    }
                });
            });
            ui.horizontal(|ui| {
                muted(ui, "邀请地址");
                short(ui, &url, ui.available_width() - 88.);
                right(ui, |ui| {
                    if ui.link("复制地址").clicked() {
                        copy(ui.ctx(), &url);
                        self.notify("地址已复制", true);
                    }
                });
            });
        });
        ui.collapsing("首次使用指南", |ui| {
            ui.label("在设置中指定允许目录和后端。注册 MCP 后重启对应客户端，再到同事页互换邀请码。");
        });
    }

    fn my_invite(&mut self, ui: &mut Ui, cfg: &Config) {
        let url = cfg.advertised_url();
        card(ui, |ui| {
            ui.horizontal(|ui| {
                title(ui, "我的邀请码");
                right(ui, |ui| {
                    if cfg.invite_token.is_empty() {
                        if ui.add(primary("生成我的邀请码")).clicked() {
                            let mut next = cfg.clone();
                            next.reset_invite(true);
                            match next.personal_invite() {
                                Ok(_) => {
                                    if self.save_cfg(next) {
                                        self.notify("已生成我的邀请码，点击「复制邀请码」即可分享", true);
                                    }
                                }
                                Err(err) => self.notify(err.to_string(), false),
                            }
                        }
                    } else {
                        if ui.add(primary("复制邀请码")).clicked() {
                            match cfg.personal_invite() {
                                Ok(code) => {
                                    copy(ui.ctx(), &code);
                                    self.notify("已复制，可发给多位同事", true);
                                }
                                Err(err) => self.notify(err.to_string(), false),
                            }
                        }
                        if ui.button("撤销").clicked() {
                            self.confirm_reset = true;
                        }
                    }
                });
            });
            muted(ui, format!("{}   ·   {}", cfg.name, url));
            if is_local(&url) {
                ui.horizontal_wrapped(|ui| {
                    ui.colored_label(GOLD, "当前地址仅限本机。邀请其他电脑前，请设置可达的内网或 VPN 地址。");
                    if ui.link("去设置").clicked() {
                        self.settings_page = 0;
                        self.tab = Tab::Settings;
                    }
                });
            }
            muted(ui, "同一个码可以发给多人。每位同事首次连接都需要你单独同意。");
            if self.confirm_reset && !cfg.invite_token.is_empty() {
                ui.horizontal_wrapped(|ui| {
                    ui.colored_label(GOLD, "撤销将清空待确认申请，已同意的连接不受影响。");
                    if ui.button("取消").clicked() {
                        self.confirm_reset = false;
                    }
                    if ui.button(RichText::new("确认撤销").color(RED)).clicked() {
                        let mut next = cfg.clone();
                        next.reset_invite(false);
                        if self.save_cfg(next) {
                            self.confirm_reset = false;
                        }
                    }
                });
            }
        });
    }
    fn pending_invites(&mut self, ui: &mut Ui, cfg: &Config) {
        if cfg.pending_requests.is_empty() {
            muted(ui, "暂时没有待确认的连接。");
        } else {
            card(ui, |ui| {
                title(ui, &format!("待确认的连接  ·  {}", cfg.pending_requests.len()));
                muted(ui, "先向同事核对 12 位确认码。同意后对方默认只能发起只读请求。");
                for (name, hash) in &cfg.pending_requests {
                    let confirm = hash.chars().take(12).collect::<String>();
                    ui.separator();
                    ui.push_id((name, hash), |ui| {
                        ui.horizontal(|ui| {
                            short(ui, &cfg.pending_label(name), ui.available_width() - 365.);
                            ui.monospace(&confirm);
                            right(ui, |ui| {
                                let approve = ui.add(primary("同意")).clicked();
                                let reject = ui.button("拒绝").clicked();
                                if approve || reject {
                                    let mut next = cfg.clone();
                                    match next.review_pairing(name, &confirm, approve) {
                                        Ok(()) => {
                                            if self.save_cfg(next) {
                                                self.notify(
                                                    format!(
                                                        "已{} {name} 的申请",
                                                        if approve { "同意" } else { "拒绝" }
                                                    ),
                                                    true,
                                                );
                                            }
                                        }
                                        Err(e) => self.notify(e.to_string(), false),
                                    }
                                }
                            });
                        });
                    });
                }
            });
        }
    }
    fn poll_pairing(&mut self, ui: &mut Ui) {
        if let Some(rx) = &self.pairing {
            match rx.try_recv() {
                Ok(status) => {
                    self.pairing = None;
                    self.pairing_status = Some(status);
                    self.check_health(ui.ctx());
                }
                Err(std::sync::mpsc::TryRecvError::Disconnected) => {
                    self.pairing = None;
                    self.pairing_status = Some(Err(anyhow::anyhow!("连接申请中断，请重新导入")));
                }
                Err(_) => {}
            }
        }
    }
    fn add_peer(&mut self, ui: &mut Ui, cfg: &Config) {
        card(ui, |ui| {
            ui.horizontal(|ui| {
                title(ui, "添加同事");
                right(ui, |ui| {
                    if cfg.has_local_peer() {
                        badge(ui, "已添加自己", GREEN);
                    } else if ui.button("添加自己").clicked() {
                        let mut c = cfg.clone();
                        match c.enable_local() {
                            Ok(_) => {
                                if self.save_cfg(c) {
                                    self.notify("已添加自己，可以直接发起本机对话", true);
                                    self.check_health(ui.ctx());
                                }
                            }
                            Err(e) => self.notify(e.to_string(), false),
                        }
                    }
                });
            });
            muted(ui, "导入自己的邀请码可直接添加本机。导入同事的邀请码后，需对方同意。");
            ui.horizontal(|ui| {
                ui.add(
                    TextEdit::singleline(&mut self.invite_in)
                        .margin(vec2(8., 6.))
                        .password(true)
                        .hint_text("粘贴邀请码")
                        .desired_width(ui.available_width() - 130.),
                );
                if ui
                    .add_enabled(self.pairing.is_none() && !self.invite_in.trim().is_empty(), primary("导入邀请码"))
                    .clicked()
                {
                    let mut c = cfg.clone();
                    self.pairing_status = None;
                    match c.import_invite(&self.invite_in) {
                        Ok((name, personal)) => {
                            if self.save_cfg(c.clone()) {
                                self.peers_page = 3;
                                self.invite_in.clear();
                                if let Some(token) = personal {
                                    let ctx = ui.ctx().clone();
                                    let (tx, rx) = std::sync::mpsc::channel();
                                    self.pairing = Some(rx);
                                    std::thread::spawn(move || {
                                        let _ = tx.send(client::request_pairing(&c, &name, &token));
                                        ctx.request_repaint();
                                    });
                                } else {
                                    self.pairing_status =
                                        Some(Ok(format!("已添加自己「{name}」，可以直接发起本机对话")));
                                    self.check_health(ui.ctx());
                                }
                            }
                        }
                        Err(e) => self.pairing_status = Some(Err(e)),
                    }
                }
            });
            if self.pairing.is_some() {
                ui.horizontal(|ui| {
                    ui.spinner();
                    muted(ui, "正在提交连接申请…");
                });
            }
            if let Some(result) = &self.pairing_status {
                match result {
                    Ok(msg) => ui.colored_label(TEAL, msg),
                    Err(e) => ui.colored_label(RED, e.to_string()),
                };
            }
        });
    }

    pub(super) fn ui_peers(&mut self, ui: &mut Ui) {
        let cfg = self.cfg.read().unwrap().clone();
        self.poll_pairing(ui);
        let pending_label = if cfg.pending_requests.is_empty() {
            "待确认".into()
        } else {
            format!("待确认 {}", cfg.pending_requests.len())
        };
        segments(
            ui,
            &mut self.peers_page,
            &[("连接列表", Tab::Peers), (&pending_label, Tab::Requests), ("我的邀请码", Tab::Overview)],
        );
        ui.add_space(2.);
        ScrollArea::vertical().id_salt(("peer_page", self.peers_page)).auto_shrink([false, false]).show(ui, |ui| {
            match self.peers_page {
                1 => return self.pending_invites(ui, &cfg),
                2 => return self.my_invite(ui, &cfg),
                3 => return self.add_peer(ui, &cfg),
                _ => {}
            }
            if cfg.peers.is_empty() {
                self.add_peer(ui, &cfg);
                return;
            }
            let health = self.health.lock().unwrap().clone();
            for (name, p) in &cfg.peers {
                ui.push_id(name, |ui| {
                    let callable = !p.outbound_token.is_empty();
                    let local = name == &cfg.name && cfg.has_local_peer();
                    let status = health.get(name);
                    let position = status.and_then(|r| r.as_ref().ok()).and_then(|v| v.position.as_deref());
                    let display = cfg.peer_label(name, position);
                    let pending = matches!(status, Some(Err(m)) if m.contains("等待对方确认"));
                    let (label, color, hint) = match status {
                        _ if !callable => ("待导入", MUTED, "未导入对方的邀请码".to_owned()),
                        Some(Ok(v)) => ("在线", GREEN, format!("在线 ({})", v.backends)),
                        Some(Err(m)) if pending => ("待对方确认", GOLD, m.clone()),
                        Some(Err(m)) => ("连接失败", RED, m.clone()),
                        None => ("检测中", MUTED, "正在检查连接".to_owned()),
                    };
                    let detail = if pending {
                        format!("确认码 {}", &config::sha256_hex(&p.outbound_token)[..12])
                    } else if p.url.is_empty() {
                        "暂无对方地址".to_owned()
                    } else {
                        p.url.clone()
                    };
                    let expanded = self.peer_details.as_ref() == Some(name);
                    list_row(ui, expanded || self.chat_peer == *name, &display, &detail, RowIcon::Peer, |ui| {
                        if icon_button(ui, Tab::Settings, "管理权限或删除连接").clicked() {
                            self.peer_details = if expanded { None } else { Some(name.clone()) };
                            self.remove_peer = None;
                        }
                        ui.add_enabled_ui(callable && !pending && !self.chat_busy.load(Ordering::SeqCst), |ui| {
                            if icon_button(ui, Tab::Chat, "发起对话").clicked() {
                                self.choose_peer(name);
                                self.tab = Tab::Chat;
                            }
                        });
                        indicator(ui, label, color).on_hover_text(hint);
                        if local {
                            badge(ui, "本机", TEAL);
                        }
                        if p.allow_write {
                            badge(ui, "可写", GOLD);
                        }
                    });
                    if expanded {
                        ui.horizontal_wrapped(|ui| {
                            muted(ui, if p.inbound_token_sha256.is_empty() { "未授权" } else { "已授权" });
                            let mut write = p.allow_write;
                            if ui.checkbox(&mut write, "允许写入本机")
                                .on_hover_text("对方本次还需勾选「请求写权限」或传入 write=true。Kiro 的命令执行范围不变。")
                                .changed()
                            {
                                let mut next = cfg.clone();
                                if let Some(peer) = next.peers.get_mut(name) {
                                    peer.allow_write = write;
                                }
                                self.save_cfg(next);
                            }
                            right(ui, |ui| {
                                if self.remove_peer.as_ref() == Some(name) {
                                    if ui.button("取消").clicked() {
                                        self.remove_peer = None;
                                    }
                                    if ui.button(RichText::new("确认删除").color(RED)).clicked() {
                                        let mut next = cfg.clone();
                                        next.peers.remove(name);
                                        if self.save_cfg(next) {
                                            self.remove_peer = None;
                                            self.peer_details = None;
                                            self.notify(format!("已删除 {name}"), true);
                                        }
                                    }
                                } else if ui.button("删除连接").clicked() {
                                    self.remove_peer = Some(name.clone());
                                }
                            });
                        });
                    }
                });
            }
        });
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use egui::{Event, Modifiers, PointerButton, RawInput};

    #[test]
    fn install_actions_follow_each_cli_and_never_apply_to_custom() {
        if !installer::SUPPORTED { return; }
        let cfg = Config {
            codex_bin: "/missing/gui-test/codex".into(),
            custom_cmd: "custom".into(),
            ..Default::default()
        };
        let store = Arc::new(Store::open(std::path::Path::new(":memory:")).unwrap());
        let mut app = App::with_store(cfg.clone(), store, false);
        let ctx = egui::Context::default();
        setup(&ctx);
        let draw = |app: &mut App| {
            let input = RawInput {
                screen_rect: Some(egui::Rect::from_min_size(egui::Pos2::ZERO, vec2(616., 480.))),
                ..Default::default()
            };
            let out = ctx.run(input, |ctx| {
                egui::CentralPanel::default().show(ctx, |ui| {
                    app.backend_rows(ui, &cfg);
                });
            });
            let count = |label: &str| out.shapes.iter().filter(|shape| {
                matches!(&shape.shape, egui::Shape::Text(text) if text.galley.text() == label)
            }).count();
            assert_eq!(count("可用"), 0);
            assert_eq!(count("默认后端"), 0);
            let installed = app.tools.as_ref().map_or(0, |t| t.paths.iter().flatten().count());
            let positions: Vec<_> = out.shapes.iter().filter_map(|shape| match &shape.shape {
                egui::Shape::Text(text) if text.galley.text() == "默认模型" => Some(text.pos.x),
                _ => None,
            }).collect();
            assert_eq!(positions.len(), installed);
            // 最小窗口下，选择框仍靠左对齐，给菜单、登录和复制控件留出空间。
            assert!(positions.iter().all(|&x| x == positions[0] && x < 210.));
            (count("安装"), count("登录"), count("使用默认命令"))
        };
        assert_eq!(draw(&mut app), (0, 0, 0));
        app.tools = Some(Tools::default());
        assert_eq!(draw(&mut app), (4, 0, 0));
        for (i, tool) in TOOLS.into_iter().enumerate() {
            let tools = app.tools.as_mut().unwrap();
            tools.paths[i] = Some(tool.command().into());
            tools.managed[i] = true;
            assert_eq!(draw(&mut app), (3 - i, i + 1, 0));
        }
        app.tools = Some(Tools {
            paths: [Some("codex".into()), None, None, None],
            alternate: [false, true, false, false],
            ..Default::default()
        });
        assert_eq!(draw(&mut app), (2, 0, 1));
        assert!(app.cli_jobs.iter().all(|job| !job.installing()));
    }

    #[test]
    fn backend_requires_two_clicks_on_the_same_row_outside_copy() {
        // 仅渲染列表，测试鼠标操作时不写入用户配置。
        let cfg = Config { codex_bin: "/missing/gui-test/codex".into(), ..Default::default() };
        let store = Arc::new(Store::open(std::path::Path::new(":memory:")).unwrap());
        let mut app = App::with_store(cfg.clone(), store, false);
        app.tools = Some(Tools { paths: [Some("codex".into()), Some("claude".into()), None, None], ..Default::default() });
        let ctx = egui::Context::default();
        setup(&ctx);
        let mut draw = |time, events| {
            let input = RawInput {
                screen_rect: Some(egui::Rect::from_min_size(egui::Pos2::ZERO, vec2(720., 480.))),
                time: Some(time),
                events,
                ..Default::default()
            };
            let mut choice = None;
            let out = ctx.run(input, |ctx| {
                egui::CentralPanel::default().frame(Frame::NONE).show(ctx, |ui| {
                    choice = app.backend_rows(ui, &cfg);
                });
            });
            let copied = out.platform_output.commands.into_iter().find_map(|cmd| match cmd {
                egui::OutputCommand::CopyText(s) => Some(s),
                _ => None,
            });
            (choice, copied)
        };
        draw(0., vec![]);
        let mut click = |time: f64, x, y| {
            let pos = egui::pos2(x, y);
            let button = |pressed| Event::PointerButton {
                pos,
                button: PointerButton::Primary,
                pressed,
                modifiers: Modifiers::NONE,
            };
            draw(time, vec![Event::PointerMoved(pos)]);
            draw(time + 0.01, vec![button(true)]);
            draw(time + 0.02, vec![button(false)])
        };
        assert_eq!(click(1., 70., 97.).0, None);
        assert_eq!(click(1.12, 70., 97.).0, Some(("claude", true)));
        assert_eq!(click(2., 100., 30.).0, None);
        assert_eq!(click(2.12, 100., 97.).0, None);
        for time in [3., 3.12] {
            assert_eq!(click(time, 690., 97.), (None, Some("claude".into())));
        }
        assert_eq!(click(4., 500., 164.).0, None);
        assert_eq!(click(4.12, 500., 164.).0, Some(("antigravity", false)));
        assert_eq!(click(5., 70., 231.).0, None);
        assert_eq!(click(5.12, 70., 231.).0, Some(("kiro", false)));
    }
}
