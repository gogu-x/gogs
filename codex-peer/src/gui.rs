//! egui desktop UI. Running the app also runs the inbound service.

use crate::client::{self, AskArgs};
use crate::codex_cfg;
use crate::config::{self, db_path, Config};
use crate::engine::Engine;
use crate::server::{self, ServerHandle};
use crate::store::{Store, Task};
use anyhow::Result;
use eframe::egui::{self, Color32, RichText};
use std::collections::HashMap;
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::{Arc, Mutex, RwLock};
use std::time::{Duration, Instant};

mod approval;
#[cfg(target_os = "linux")]
pub use approval::wayland::run_dialog;
mod cli;
mod conversations;
mod model_picker;
mod overview;
mod settings;
mod style;
mod window;
mod workflow;
use egui::{vec2, Frame, ScrollArea, TextEdit, Ui};
use style::*;

const APP_NAME: &str = "Codex Peer";

#[derive(PartialEq, Clone, Copy, Hash)]
enum Tab {
    Overview,
    Peers,
    Requests,
    Chat,
    Settings,
}

struct ChatLine {
    who: String,
    text: String,
}

struct App {
    cfg: Arc<RwLock<Config>>,
    store: Arc<Store>,
    engine: Arc<Engine>,
    server: Option<ServerHandle>,
    server_err: Option<String>,
    tab: Tab,
    toast: Option<(String, bool, Instant)>,

    tools: Option<overview::Tools>,
    probe: Option<std::sync::mpsc::Receiver<overview::Tools>>,
    model_lists: [model_picker::Picker; crate::installer::TOOLS.len()],
    cli_jobs: [cli::CliJob; crate::installer::TOOLS.len()],
    probed_at: Instant,
    overview_page: usize,
    last_backend_click: Option<&'static str>,
    peers_page: usize,
    peer_details: Option<String>,
    settings_page: usize,
    save_state: settings::SaveState,
    remove_peer: Option<String>,
    filter: String,
    // settings editor
    edit: Config,
    dirs_text: String,
    extra_text: String,
    claude_extra_text: String,
    agy_extra_text: String,
    kiro_extra_text: String,

    // peers
    confirm_reset: bool,
    pairing: Option<std::sync::mpsc::Receiver<Result<String>>>,
    pairing_status: Option<Result<String>>,
    invite_in: String,
    health: Arc<Mutex<HashMap<String, Result<client::PeerHealth, String>>>>,

    // requests
    tasks: Vec<Task>,
    tasks_at: Instant,
    selected: Option<String>,

    // chat
    chat_peer: String,
    chat_backend: String,
    chat_thread: String,
    chat_cwd: String,
    chat_write: bool,
    chat_input: String,
    chat_log: Arc<Mutex<Vec<ChatLine>>>,
    chat_thread_out: Arc<Mutex<Option<String>>>,
    chat_busy: Arc<AtomicBool>,
    chat_approval: Arc<AtomicBool>,
    progress: workflow::Progress,
}

pub fn run() -> Result<()> {
    let opts = eframe::NativeOptions {
        viewport: egui::ViewportBuilder::default()
            .with_title(APP_NAME)
            .with_decorations(!window::custom_frame())
            // X11 的子窗口和主窗口共用同一套 GL 配置。
            .with_transparent(cfg!(target_os = "linux") && !window::custom_frame())
            .with_inner_size([1100.0, 780.0])
            .with_min_inner_size([720.0, 480.0]),
        ..Default::default()
    };
    eframe::run_native("codex-peer", opts, Box::new(|cc| Ok(Box::new(App::new(cc)))))
        .map_err(|e| anyhow::anyhow!("界面启动失败: {e}"))
}

fn load_cjk_font(ctx: &egui::Context) {
    let mut candidates: Vec<String> = vec![];
    if let Ok(p) = std::env::var("CODEX_PEER_FONT") {
        candidates.push(p);
    }
    #[cfg(windows)]
    candidates.extend(
        ["msyh.ttc", "msyh.ttf", "msyhl.ttc", "simhei.ttf", "simsun.ttc", "Deng.ttf"]
            .iter()
            .map(|f| format!("{}\\Fonts\\{f}", std::env::var("WINDIR").unwrap_or_else(|_| "C:\\Windows".into()))),
    );
    #[cfg(target_os = "macos")]
    candidates.extend(
        [
            "/System/Library/Fonts/PingFang.ttc",
            "/System/Library/Fonts/Hiragino Sans GB.ttc",
            "/System/Library/Fonts/STHeiti Medium.ttc",
            "/System/Library/Fonts/STHeiti Light.ttc",
            "/Library/Fonts/Arial Unicode.ttf",
            "/System/Library/Fonts/Supplemental/Arial Unicode.ttf",
        ]
        .iter()
        .map(|s| s.to_string()),
    );
    #[cfg(all(unix, not(target_os = "macos")))]
    candidates.extend(
        [
            "/usr/share/fonts/opentype/noto/NotoSansCJK-Regular.ttc",
            "/usr/share/fonts/noto-cjk/NotoSansCJK-Regular.ttc",
            "/usr/share/fonts/google-noto-cjk/NotoSansCJK-Regular.ttc",
            "/usr/share/fonts/opentype/noto/NotoSansCJKsc-Regular.otf",
            "/usr/share/fonts/truetype/wqy/wqy-microhei.ttc",
            "/usr/share/fonts/wenquanyi/wqy-microhei/wqy-microhei.ttc",
            "/usr/share/fonts/truetype/wqy/wqy-zenhei.ttc",
            "/usr/share/fonts/truetype/droid/DroidSansFallbackFull.ttf",
            "/usr/share/fonts/TTF/DroidSansFallbackFull.ttf",
        ]
        .iter()
        .map(|s| s.to_string()),
    );
    for path in candidates {
        if let Ok(bytes) = std::fs::read(&path) {
            let mut fonts = egui::FontDefinitions::default();
            let mut font = egui::FontData::from_owned(bytes);
            if path.ends_with("NotoSansCJK-Regular.ttc") {
                font.index = 2;
            }
            fonts.font_data.insert("cjk".into(), font.into());
            for fam in [egui::FontFamily::Proportional, egui::FontFamily::Monospace] {
                fonts.families.entry(fam).or_default().push("cjk".into());
            }
            ctx.set_fonts(fonts);
            return;
        }
    }
}

fn copy(ctx: &egui::Context, text: &str) {
    ctx.copy_text(text.to_owned());
}

impl App {
    fn new(cc: &eframe::CreationContext) -> Self {
        load_cjk_font(&cc.egui_ctx);
        setup(&cc.egui_ctx);
        let first_run = !Config::exists();
        let cfg = Config::load_or_default();
        let store = Arc::new(Store::open(&db_path()).expect("无法打开数据库"));
        let mut app = Self::with_store(cfg, store, first_run);
        app.engine.approvals.attach(cc.egui_ctx.clone());
        workflow::watch(&app.engine, &cc.egui_ctx, app.progress.offline());
        #[cfg(target_os = "linux")]
        if window::custom_frame() {
            approval::wayland::listen(&app.engine);
        }
        if first_run {
            app.notify("首次使用：请先填写本机名、监听地址和允许访问的目录，然后点「保存设置」", true);
        } else {
            app.start_server();
            app.check_health(&cc.egui_ctx);
        }
        app
    }

    fn with_store(cfg: Config, store: Arc<Store>, first_run: bool) -> Self {
        let shared = Arc::new(RwLock::new(cfg.clone()));
        let engine = Engine::new(shared.clone(), store.clone());
        Self {
            cfg: shared,
            store,
            engine,
            server: None,
            server_err: None,
            tab: if first_run { Tab::Settings } else { Tab::Overview },
            toast: None,
            dirs_text: cfg.allowed_dirs.join("\n"),
            extra_text: cfg.codex_extra_args.join(" "),
            claude_extra_text: cfg.claude_extra_args.join(" "),
            agy_extra_text: cfg.agy_extra_args.join(" "),
            kiro_extra_text: cfg.kiro_extra_args.join(" "),
            edit: cfg,
            tools: None,
            probe: None,
            cli_jobs: Default::default(),
            model_lists: Default::default(),
            probed_at: Instant::now(),
            overview_page: 0,
            last_backend_click: None,
            peers_page: 0,
            peer_details: None,
            settings_page: 0,
            save_state: settings::SaveState::Idle,
            remove_peer: None,
            filter: String::new(),
            confirm_reset: false,
            pairing: None,
            pairing_status: None,
            invite_in: String::new(),
            health: Arc::new(Mutex::new(HashMap::new())),
            tasks: vec![],
            tasks_at: Instant::now() - Duration::from_secs(10),
            selected: None,
            chat_peer: String::new(),
            chat_backend: String::new(),
            chat_thread: String::new(),
            chat_cwd: String::new(),
            chat_write: false,
            chat_input: String::new(),
            chat_log: Arc::new(Mutex::new(vec![])),
            chat_thread_out: Arc::new(Mutex::new(None)),
            chat_busy: Arc::new(AtomicBool::new(false)),
            chat_approval: Default::default(),
            progress: Default::default(),
        }
    }

    fn notify(&mut self, msg: impl Into<String>, ok: bool) {
        self.toast = Some((msg.into(), ok, Instant::now()));
    }

    fn start_server(&mut self) {
        if let Some(s) = self.server.take() {
            s.stop();
        }
        let listen = self.cfg.read().unwrap().listen.clone();
        match server::start(self.engine.clone(), &listen) {
            Ok(h) => {
                self.server = Some(h);
                self.server_err = None;
            }
            Err(e) => self.server_err = Some(e.to_string()),
        }
    }

    fn stop_server(&mut self) {
        if let Some(s) = self.server.take() {
            s.stop();
        }
    }

    fn persist_config(&mut self, mut c: Config) -> Result<()> {
        let mut current = self.cfg.write().unwrap();
        c.save()?;
        *current = c;
        Ok(())
    }

    fn save_cfg(&mut self, c: Config) -> bool {
        match self.persist_config(c) {
            Ok(()) => true,
            Err(e) => {
                self.notify(format!("保存失败 · {e}"), false);
                false
            }
        }
    }

    fn check_health(&self, ctx: &egui::Context) {
        let cfg = self.cfg.read().unwrap().clone();
        let health = self.health.clone();
        let ctx = ctx.clone();
        std::thread::spawn(move || {
            for (name, p) in &cfg.peers {
                let r = if p.outbound_token.is_empty() {
                    Err("未导入对方邀请码".to_string())
                } else {
                    client::health(&cfg, name).map_err(|e| e.to_string())
                };
                health.lock().unwrap().insert(name.clone(), r);
                ctx.request_repaint();
            }
        });
    }
}

fn fmt_time(ts: f64) -> String {
    let secs = ts as i64;
    let now = crate::store::now() as i64;
    let d = now - secs;
    if d < 60 {
        "刚刚".into()
    } else if d < 3600 {
        format!("{}分钟前", d / 60)
    } else if d < 86400 {
        format!("{}小时前", d / 3600)
    } else {
        format!("{}天前", d / 86400)
    }
}

impl App {
    fn render(&mut self, ctx: &egui::Context) {
        ctx.request_repaint_after(Duration::from_secs(1));
        self.poll_cli_jobs();
        let compact = ctx.screen_rect().width() < 900.;
        let custom = window::custom_frame();
        if custom {
            window::title_bar(ctx);
        }
        self.engine.reload_if_changed();
        if let Some(err) = self.server_err.clone() {
            egui::TopBottomPanel::top("listener_error").show(ctx, |ui| {
                ui.horizontal_wrapped(|ui| {
                    ui.colored_label(RED, format!("本窗口（{}）未接收请求 · {err}", server::VERSION));
                    if ui.button("重试接收").clicked() {
                        self.start_server();
                    }
                });
            });
        }
        self.sidebar(ctx, compact, custom);
        if let Some((msg, ok, at)) = &self.toast {
            if at.elapsed() > Duration::from_secs(7) {
                self.toast = None;
            } else {
                let mut close = false;
                egui::TopBottomPanel::bottom("toast").frame(Frame::NONE.inner_margin(10.).fill(Color32::WHITE)).show(
                    ctx,
                    |ui| {
                        ui.horizontal(|ui| {
                            close = ui.small_button("关闭").clicked();
                            ui.add(egui::Label::new(RichText::new(msg).color(if *ok { GREEN } else { RED })).wrap());
                        });
                    },
                );
                if close {
                    self.toast = None;
                }
            }
        }
        let pad = if compact { 16 } else { 24 };
        egui::CentralPanel::default()
            .frame(Frame::NONE.fill(Color32::WHITE).inner_margin(egui::Margin {
                left: pad,
                right: pad,
                top: 10,
                bottom: 12,
            }))
            .show(ctx, |ui| {
                if matches!(self.tab, Tab::Overview | Tab::Requests)
                    && self.tasks_at.elapsed() >= Duration::from_secs(1)
                {
                    let limit = if self.tab == Tab::Overview { 3 } else { 100 };
                    if let Ok(rows) = self.store.recent_tasks(limit) {
                        self.tasks = rows;
                    }
                    self.tasks_at = Instant::now();
                }
                let header = ui.horizontal(|ui| {
                    ui.set_min_height(32.);
                    let (r, _) = ui.allocate_exact_size(vec2(23., 24.), egui::Sense::hover());
                    icon(ui.painter(), r.center(), self.tab, ORANGE);
                    ui.label(RichText::new(self.tab.label()).size(17.).strong());
                    if matches!(self.tab, Tab::Overview | Tab::Peers) {
                        ui.add_space(8.);
                        let (state, color) = self.service_state();
                        let text = if self.tab == Tab::Overview {
                            format!("{}   ·   {}", state, backend(&self.cfg.read().unwrap().default_backend))
                        } else {
                            let n = self.cfg.read().unwrap().peers.len();
                            format!("{n} 个连接")
                        };
                        let pill = Frame::NONE
                            .corner_radius(16.)
                            .stroke((1., LINE))
                            .inner_margin(egui::Margin::symmetric(10, 4))
                            .show(ui, |ui| {
                                indicator(ui, &text, if self.tab == Tab::Overview { color } else { TEAL });
                            });
                        if self.tab == Tab::Overview
                            && pill.response.interact(egui::Sense::click()).on_hover_text("查看接收服务").clicked()
                        {
                            self.overview_page = 2;
                        }
                    }
                    right(ui, |ui| match self.tab {
                        Tab::Overview => {
                            if ui.add(primary("＋  发起对话")).clicked() {
                                self.tab = Tab::Chat;
                            }
                            if icon_button(ui, Tab::Peers, "管理同事").clicked() {
                                self.tab = Tab::Peers;
                            }
                        }
                        Tab::Peers => {
                            if self.peers_page == 3 {
                                if ui.button("返回列表").clicked() {
                                    self.peers_page = 0;
                                }
                            } else if ui.add(primary("＋  添加同事")).clicked() {
                                self.peers_page = 3;
                            }
                            if ui.button("刷新状态").clicked() {
                                self.pairing_status = None;
                                self.health.lock().unwrap().clear();
                                self.check_health(ui.ctx());
                            }
                        }
                        Tab::Requests => {
                            ui.add(
                                TextEdit::singleline(&mut self.filter)
                                    .margin(vec2(8., 6.))
                                    .hint_text("搜索同事、请求或目录")
                                    .desired_width(230.),
                            );
                        }
                        Tab::Chat => {
                            if ui.add_enabled(!self.chat_busy.load(Ordering::SeqCst), primary("＋  新建会话")).clicked()
                            {
                                self.reset_chat();
                            }
                        }
                        Tab::Settings => self.settings_actions(ui),
                    });
                });
                let line = header.response.rect.bottom() + 10.;
                ui.painter().hline(ui.max_rect().expand(f32::from(pad)).x_range(), line, (1., LINE));
                ui.add_space(15.);
                if self.tab == Tab::Settings {
                    self.settings_message(ui);
                }
                ui.spacing_mut().item_spacing.y = 9.;
                ui.push_id(self.tab, |ui| match self.tab {
                    Tab::Requests => self.ui_requests(ui),
                    Tab::Chat => self.ui_chat(ui),
                    Tab::Peers => self.ui_peers(ui),
                    _ => {
                        ScrollArea::vertical().auto_shrink([false, false]).show(ui, |ui| match self.tab {
                            Tab::Overview => self.ui_overview(ui),
                            Tab::Settings => self.ui_settings(ui),
                            _ => {}
                        });
                    }
                });
            });
        self.workflow_tick(ctx);
        if custom {
            window::resize_edges(ctx);
        }
        if custom {
            #[cfg(target_os = "linux")]
            self.show_inline_approval(ctx);
        } else {
            self.show_approval(ctx);
        }
    }
}
impl eframe::App for App {
    #[cfg(target_os = "linux")]
    fn raw_input_hook(&mut self, _ctx: &egui::Context, input: &mut egui::RawInput) {
        use egui::{Event, ImeEvent};

        // Linux 输入法可直接提交选词或标点，不一定先发送预编辑事件。
        // 在提交前让 egui 记录当前选区，否则它会沿用上次的光标位置并丢弃本次输入。
        for i in (0..input.events.len()).rev() {
            if matches!(&input.events[i], Event::Ime(ImeEvent::Commit(text)) if !text.is_empty()) {
                input.events.insert(i, Event::Ime(ImeEvent::Enabled));
            }
        }
    }

    fn update(&mut self, ctx: &egui::Context, _frame: &mut eframe::Frame) {
        self.render(ctx);
    }
    fn clear_color(&self, _visuals: &egui::Visuals) -> [f32; 4] {
        // 主界面由面板铺满，独立审批窗的圆角外需要透明。
        [0.; 4]
    }
    fn on_exit(&mut self, _gl: Option<&eframe::glow::Context>) {
        for job in &mut self.cli_jobs {
            job.stop_login();
        }
        self.stop_server();
        self.engine.shutdown();
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn fixture() -> App {
        let mut cfg = Config {
            name: "demo".into(),
            codex_bin: "/missing/peer-gui-test/codex".into(),
            desktop_notify: false,
            ..Default::default()
        };
        cfg.enable_local().unwrap();
        let db = Store::open(std::path::Path::new(":memory:")).unwrap();
        App::with_store(cfg, Arc::new(db), false)
    }

    #[cfg(target_os = "linux")]
    #[test]
    fn linux_ime_commits_at_current_cursor_with_or_without_preedit() {
        use eframe::App as _;
        use egui::{Event, ImeEvent, Modifiers, PointerButton, RawInput};

        let mut app = fixture();
        let ctx = egui::Context::default();
        setup(&ctx);
        let frame = |app: &mut App, events| {
            let mut input = RawInput {
                events,
                screen_rect: Some(egui::Rect::from_min_size(egui::Pos2::ZERO, vec2(1100., 780.))),
                ..Default::default()
            };
            app.raw_input_hook(&ctx, &mut input);
            ctx.run(input, |ctx| app.render(ctx))
        };
        let focus = |app: &mut App, hint: &str| {
            frame(app, vec![]);
            let out = frame(app, vec![]);
            let pos = out
                .shapes
                .iter()
                .find_map(|s| match &s.shape {
                    egui::Shape::Text(t) if t.galley.text().starts_with(hint) => Some(t.pos + vec2(3., 5.)),
                    _ => None,
                })
                .expect("找不到输入框");
            for pressed in [true, false] {
                frame(
                    app,
                    vec![
                        Event::PointerMoved(pos),
                        Event::PointerButton {
                            pos,
                            button: PointerButton::Primary,
                            pressed,
                            modifiers: Modifiers::NONE,
                        },
                    ],
                );
            }
            assert!(frame(app, vec![]).platform_output.ime.is_some());
        };
        // Linux 输入法可在候选框内显示拼音，只送出清除预编辑和最终提交事件。
        let commit = |text: &str| {
            vec![
                Event::Ime(ImeEvent::Disabled),
                Event::Ime(ImeEvent::Commit(text.into())),
                Event::Ime(ImeEvent::Disabled),
            ]
        };
        app.tab = Tab::Settings;
        focus(&mut app, "选填，同事可见");
        frame(&mut app, commit("测试"));
        frame(&mut app, commit("开发"));
        assert_eq!(app.edit.position, "测试开发");

        // 有内联预编辑时，选中的词应替换拼音，后续标点也只能插入一次。
        focus(&mut app, "留空使用首个允许目录");
        frame(&mut app, vec![Event::Text("/tmp/".into())]);
        frame(&mut app, vec![Event::Ime(ImeEvent::Enabled), Event::Ime(ImeEvent::Preedit("ceshi".into()))]);
        frame(&mut app, commit("测试"));
        assert_eq!(app.edit.default_cwd, "/tmp/测试");

        app.tab = Tab::Chat;
        focus(&mut app, "输入消息");
        frame(&mut app, vec![Event::Text("Rust ".into())]);
        frame(&mut app, [commit("开发"), commit("，"), commit("测试")].concat());
        assert_eq!(app.chat_input, "Rust 开发，测试");
        assert_eq!(app.edit.position, "测试开发");
    }

    #[test]
    fn local_targets() {
        for address in ["127.0.0.1:8765", "http://localhost:8765", "http://[::1]:8765"] {
            assert!(overview::is_local(address));
        }
        for address in ["", "http://192.0.2.2:8765", "https://localhost.example.org"] {
            assert!(!overview::is_local(address));
        }
    }

    #[test]
    fn changing_peer_resets_recipient_specific_state() {
        let mut app = fixture();
        app.choose_peer("first");
        app.chat_thread = "old".into();
        app.chat_input = "private draft".into();
        app.chat_write = true;
        app.chat_backend = "claude".into();
        app.chat_cwd = "/tmp/project".into();
        *app.chat_thread_out.lock().unwrap() = Some("old".into());
        app.choose_peer("second");
        assert!(!app.chat_write);
        assert!(app.chat_input.is_empty() && app.chat_thread.is_empty());
        assert!(app.chat_backend.is_empty() && app.chat_cwd.is_empty());
        assert!(app.chat_thread_out.lock().unwrap().is_none());
    }

    #[test]
    fn approval_modal_click_at_minimum_window_size() {
        let app = fixture();
        let ctx = egui::Context::default();
        setup(&ctx);
        app.engine.approvals.attach(ctx.clone());
        let dir = tempfile::tempdir().unwrap();
        let cwd = dunce::canonicalize(dir.path()).unwrap().display().to_string();
        app.cfg.write().unwrap().allowed_dirs = vec![cwd.clone()];
        let task = Task {
            id: "gui".into(), peer: "demo".into(), cwd, sandbox: "read-only".into(),
            status: "running".into(), backend: "codex".into(), message: "检查状态".repeat(200),
            ..Default::default()
        };
        app.store.create_task(&task).unwrap();
        let identity = app.cfg.read().unwrap().peers["demo"].inbound_token_sha256.clone();
        let turn = crate::approval::Turn::new(app.engine.approvals.clone(), app.store.clone(), app.cfg.clone(), &task, identity);
        let mut approvals = crate::approval::CodexApprovals::default();
        let request = serde_json::json!({"id":1, "method":"item/commandExecution/requestApproval",
            "params":{"threadId":"th","turnId":"t","command":"git status"}});
        approvals.handle(&request, "th", "t", Some(&turn));
        let screen = egui::Rect::from_min_size(egui::Pos2::ZERO, vec2(720.,480.));
        let frame = |events|ctx.run(egui::RawInput {
            screen_rect: Some(screen), events, ..Default::default()
        }, |c| app.show_approval(c));
        for _ in 0..3 { let _ = frame(vec![]); }
        let out = frame(vec![]);
        let pos = out.shapes.iter().find_map(|s| {
            if let egui::Shape::Text(t) = &s.shape {
                if t.galley.text() == "仅允许本次" { return Some(t.visual_bounding_rect().center()); }
            }
            None
        }).expect("找不到单次审批按钮");
        assert!(screen.contains(pos));
        for pressed in [true,false] {
            let _ = frame(vec![egui::Event::PointerMoved(pos), egui::Event::PointerButton {
                pos, button: egui::PointerButton::Primary, pressed, modifiers: egui::Modifiers::NONE
            }]);
        }
        assert_eq!(approvals.poll()[0]["result"]["decision"], "accept");
    }

    #[test]
    fn desktop_approval_close_denies_only_the_shown_request() {
        let app = fixture();
        let ctx = egui::Context::default();
        ctx.set_embed_viewports(false);
        app.engine.approvals.attach(ctx.clone());
        let dir = tempfile::tempdir().unwrap();
        let cwd = dunce::canonicalize(dir.path()).unwrap().display().to_string();
        app.cfg.write().unwrap().allowed_dirs = vec![cwd.clone()];
        let task = Task {
            id: "desktop".into(), peer: "demo".into(), cwd, sandbox: "read-only".into(),
            status: "running".into(), backend: "codex".into(), ..Default::default()
        };
        app.store.create_task(&task).unwrap();
        let identity = app.cfg.read().unwrap().peers["demo"].inbound_token_sha256.clone();
        let turn = crate::approval::Turn::new(app.engine.approvals.clone(), app.store.clone(), app.cfg.clone(), &task, identity);
        let mut approvals = crate::approval::CodexApprovals::default();
        for id in [1, 2] {
            let req = serde_json::json!({"id":id, "method":"item/commandExecution/requestApproval",
                "params":{"threadId":"th","turnId":"t","command":"git status"}});
            approvals.handle(&req, "th", "t", Some(&turn));
        }
        let root = egui::ViewportId::ROOT;
        let desktop = || {
            let mut input = egui::RawInput::default();
            input.viewports.get_mut(&root).unwrap().minimized = Some(true);
            ctx.run(input, |c| app.show_approval(c)).viewport_output
        };
        let first = desktop();
        let (&id, window) = first.iter().find(|(id, _)| **id != root).unwrap();
        assert_eq!(first.len(), 2);
        assert_eq!(window.builder.window_level, Some(egui::WindowLevel::AlwaysOnTop));
        assert_eq!(window.builder.active, Some(false));
        assert_eq!(window.builder.decorations, Some(false));
        assert_eq!(window.builder.position, None);
        assert_eq!(window.builder.transparent, Some(true));
        assert_eq!(window.builder.taskbar, Some(false));
        assert_eq!(window.builder.inner_size, Some(vec2(480., 232.)));
        assert_eq!(window.builder.min_inner_size, window.builder.max_inner_size);
        assert!(!first[&root].commands.iter().any(|cmd| matches!(cmd,
            egui::ViewportCommand::Focus | egui::ViewportCommand::RequestUserAttention(_)
        )));
        let cb = window.viewport_ui_cb.as_ref().unwrap();
        let mut close = egui::RawInput {viewport_id: id, ..Default::default()};
        let info = close.viewports.entry(id).or_default();
        info.parent = Some(root);
        info.events.push(egui::ViewportEvent::Close);
        let _ = ctx.run(close.clone(), |c| cb(c));
        let replies = approvals.poll();
        assert_eq!(replies.len(), 1);
        assert_eq!(replies[0]["id"], 1);
        assert_eq!(replies[0]["result"]["decision"], "decline");
        let second = desktop();
        assert_eq!(second.len(), 2);
        assert!(!second.contains_key(&id));
        let _ = ctx.run(close, |c| cb(c));
        assert!(approvals.poll().is_empty());
        assert_eq!(app.engine.approvals.front().unwrap().1, 1);
        turn.stop();
        assert_eq!(desktop().len(), 1);
    }

    #[test]
    fn navigate_and_filter_requests() {
        let mut app = fixture();
        app.tab = Tab::Peers;
        for peer in ["alice", "bob"] {
            app.store
                .create_task(&Task {
                    id: peer.into(),
                    peer: peer.into(),
                    message: format!("from {peer}"),
                    status: "done".into(),
                    ..Task::default()
                })
                .unwrap();
        }
        let ctx = egui::Context::default();
        setup(&ctx);
        let frame = |state: &mut App, events| {
            let input = egui::RawInput {
                screen_rect: Some(egui::Rect::from_min_size(egui::Pos2::ZERO, vec2(720., 480.))),
                events,
                ..Default::default()
            };
            let _ = ctx.run(input, |c| state.render(c));
        };
        frame(&mut app, vec![]);
        let pos = egui::pos2(34., if window::custom_frame() { 140. } else { 130. });
        for pressed in [true, false] {
            frame(
                &mut app,
                vec![
                    egui::Event::PointerMoved(pos),
                    egui::Event::PointerButton {
                        pos,
                        button: egui::PointerButton::Primary,
                        pressed,
                        modifiers: egui::Modifiers::NONE,
                    },
                ],
            );
        }
        assert!(app.tab == Tab::Requests);
        for (query, expected) in [("BOB", "bob"), ("from ali", "alice")] {
            app.filter = query.into();
            frame(&mut app, vec![]);
            assert_eq!(app.selected.as_deref(), Some(expected));
        }
    }

    #[test]
    fn save_click_and_shortcut_show_errors_immediately() {
        use egui::{Event, Key, Modifiers, PointerButton, RawInput};
        let mut app = fixture();
        app.tab = Tab::Settings;
        // 使用无效输入验证点击和错误展示，避免测试写入真实配置。
        app.edit.name.clear();
        let ctx = egui::Context::default();
        setup(&ctx);
        let frame = |app: &mut App, events| {
            let input = RawInput {
                events,
                screen_rect: Some(egui::Rect::from_min_size(egui::Pos2::ZERO, vec2(720., 480.))),
                ..Default::default()
            };
            let out = ctx.run(input, |ctx| app.render(ctx));
            out.shapes.iter().any(|s| matches!(&s.shape,egui::Shape::Text(t) if t.galley.text()=="保存失败"))
        };
        frame(&mut app, vec![]);
        let pos = egui::pos2(662., if window::custom_frame() { 74. } else { 26. });
        let click = |pressed| {
            vec![
                Event::PointerMoved(pos),
                Event::PointerButton { pos, button: PointerButton::Primary, pressed, modifiers: Modifiers::NONE },
            ]
        };
        frame(&mut app, click(true));
        assert!(frame(&mut app, click(false)));
        assert!(matches!(&app.save_state,settings::SaveState::Failed(msg) if msg.contains("本机名")));
        app.restore_settings();
        assert!(!frame(&mut app, vec![]));
        app.edit.listen.clear();
        let shortcut =
            Event::Key { key: Key::S, physical_key: None, pressed: true, repeat: false, modifiers: Modifiers::COMMAND };
        assert!(frame(&mut app, vec![shortcut]));
        assert!(matches!(&app.save_state,settings::SaveState::Failed(msg) if msg.contains("监听地址")));
        assert!(frame(&mut app, vec![]));
    }

    #[test]
    fn settings_is_in_main_navigation_only() {
        use egui::{Event, Modifiers, PointerButton, RawInput};
        for (width, height, x) in [(1005., 703., 165.), (720., 480., 50.)] {
            let mut app = fixture();
            app.tab = Tab::Peers;
            app.cfg.write().unwrap().name = "a_very_long_local_account_name".into();
            let ctx = egui::Context::default();
            setup(&ctx);
            let click = |app: &mut App, pos| {
                let mut frame = |events| {
                    let input = RawInput {
                        events,
                        screen_rect: Some(egui::Rect::from_min_size(egui::Pos2::ZERO, vec2(width, height))),
                        ..Default::default()
                    };
                    let _ = ctx.run(input, |ctx| app.render(ctx));
                };
                frame(vec![]);
                frame(vec![Event::PointerMoved(pos)]);
                for pressed in [true, false] {
                    frame(vec![Event::PointerButton {
                        pos,
                        button: PointerButton::Primary,
                        pressed,
                        modifiers: Modifiers::NONE,
                    }]);
                }
            };
            click(&mut app, egui::pos2(x, height - 28.));
            assert!(app.tab == Tab::Peers);
            let y = if window::custom_frame() { window::HEIGHT + 160. } else { 198. };
            click(&mut app, egui::pos2(x, y));
            assert!(app.tab == Tab::Settings);
        }
    }

    #[test]
    fn navigate_peer_controls() {
        use egui::{Event, Modifiers, PointerButton, RawInput};
        let mut app = fixture();
        app.tab = Tab::Peers;
        let ctx = egui::Context::default();
        setup(&ctx);
        let frame = |app: &mut App, events| {
            let input = RawInput {
                screen_rect: Some(egui::Rect::from_min_size(egui::Pos2::ZERO, vec2(1005., 703.))),
                events,
                ..Default::default()
            };
            let _ = ctx.run(input, |ctx| app.render(ctx));
        };
        let click = |app: &mut App, x: f32, y: f32| {
            let pos = egui::pos2(x, y + if window::custom_frame() { window::HEIGHT } else { 0. });
            frame(app, vec![]);
            frame(app, vec![Event::PointerMoved(pos)]);
            for pressed in [true, false] {
                frame(
                    app,
                    vec![Event::PointerButton {
                        pos,
                        button: PointerButton::Primary,
                        pressed,
                        modifiers: Modifiers::NONE,
                    }],
                );
            }
        };
        click(&mut app, 495., 82.);
        assert_eq!(app.peers_page, 2);
        click(&mut app, 925., 26.);
        assert_eq!(app.peers_page, 3);
        click(&mut app, 270., 82.);
        assert_eq!(app.peers_page, 0);
        click(&mut app, 950., 141.);
        assert_eq!(app.peer_details.as_deref(), Some("demo"));
        click(&mut app, 912., 141.);
        assert!(app.tab == Tab::Chat);
        assert_eq!(app.chat_peer, "demo");
    }
}
