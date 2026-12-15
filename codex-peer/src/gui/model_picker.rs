use super::*;
use crate::{installer::Tool, models::Model};
use std::sync::mpsc::{self, Receiver, TryRecvError};

#[derive(Default)]
pub(super) struct Picker {
    path: String,
    items: Vec<Model>,
    pending: Option<Receiver<Result<Vec<Model>>>>,
    error: Option<String>,
}

impl Picker {
    fn poll(&mut self) {
        let Some(rx) = &self.pending else { return };
        match rx.try_recv() {
            Ok(Ok(items)) => self.items = items,
            Ok(Err(e)) => self.error = Some(e.to_string()),
            Err(TryRecvError::Empty) => return,
            Err(_) => self.error = Some("模型查询中断".into()),
        }
        self.pending = None;
    }

    fn caption(&self, id: &str) -> String {
        if id.is_empty() {
            return "默认模型".into();
        }
        let Some(m) = self.items.iter().find(|m| m.id == id) else {
            return id.into();
        };
        if self.items.iter().any(|other| other.id != m.id && other.name == m.name) {
            format!("{} · {}", m.name, m.id)
        } else {
            m.name.clone()
        }
    }
}

fn model_button(ui: &mut Ui, caption: &str, selected: &str) -> egui::Response {
    let width = ui.available_width().min(226.);
    let (rect, response) = ui.allocate_exact_size(vec2(width, 25.), egui::Sense::click());
    response.widget_info(|| egui::WidgetInfo::labeled(egui::WidgetType::ComboBox, ui.is_enabled(), caption));
    let open = ui.memory(|m| m.is_popup_open(response.id.with("models")));
    let focused = open || response.hovered() || response.has_focus();
    let edge = if focused { ACCENT } else { LINE };
    let color = if selected.is_empty() && !focused { MUTED } else { TEAL };
    let p = ui.painter();
    p.rect(rect, 7., Color32::WHITE, (1., edge), egui::StrokeKind::Inside);
    let mut job = egui::text::LayoutJob::simple_singleline(caption.into(), egui::FontId::proportional(13.), color);
    job.wrap = egui::text::TextWrapping::truncate_at_width(width - 38.);
    let text = p.layout_job(job);
    p.galley(rect.left_center() + vec2(10., -text.size().y / 2.), text, color);
    let c = rect.right_center() - vec2(14., 0.);
    let dy = if open { -2. } else { 2. };
    p.add(egui::Shape::line(
        vec![c + vec2(-4., -dy), c + vec2(0., dy), c + vec2(4., -dy)],
        (1.5, color),
    ));
    if open {
        response
    } else {
        response.on_hover_text(if selected.is_empty() { "选择模型" } else { selected })
    }
}

fn option(ui: &mut Ui, selected: bool, caption: &str, hint: &str) -> bool {
    let label = RichText::new(caption).color(if selected { TEAL } else { INK });
    let row = ui.selectable_label(selected, label).on_hover_text(hint);
    if selected {
        let c = row.rect.left_center();
        ui.painter()
            .rect_filled(egui::Rect::from_center_size(c + vec2(2., 0.), vec2(3., 14.)), 1.5, TEAL);
    }
    row.clicked()
}

impl App {
    pub(super) fn model_picker(
        &mut self,
        ui: &mut Ui,
        cfg: &Config,
        i: usize,
        tool: Tool,
        path: &str,
    ) -> egui::Response {
        let picker = &mut self.model_lists[i];
        if picker.path != path {
            *picker = Picker {
                path: path.into(),
                ..Default::default()
            };
        }
        picker.poll();
        let selected = tool.split_model(tool.args(cfg)).0.unwrap_or("");
        let mut choice = None;
        let mut load = false;
        let response = model_button(ui, &picker.caption(selected), selected);
        let popup = response.id.with("models");
        if response.clicked() {
            ui.memory_mut(|m| m.toggle_popup(popup));
        }
        // 只给弹层留出间距，不扩大按钮的点击范围。
        let mut anchor = response.clone();
        anchor.rect = anchor.rect.expand2(vec2(0., 5.));
        let screen = ui.ctx().screen_rect().shrink(18.);
        let below = screen.bottom() - anchor.rect.bottom();
        let above = anchor.rect.top() - screen.top();
        let (side, space) = if below >= 320. || below >= above {
            (egui::AboveOrBelow::Below, below)
        } else {
            (egui::AboveOrBelow::Above, above)
        };
        let width = (screen.right() - response.rect.left() - 16.).clamp(160., 304.);
        egui::popup_above_or_below_widget(
            ui,
            popup,
            &anchor,
            side,
            egui::PopupCloseBehavior::CloseOnClickOutside,
            |ui| {
                ui.set_width(width);
                ui.spacing_mut().item_spacing.y = 3.;
                ui.spacing_mut().button_padding = vec2(10., 5.);
                ui.spacing_mut().interact_size.y = 28.;
                ui.style_mut().wrap_mode = Some(egui::TextWrapMode::Truncate);
                ui.visuals_mut().selection.bg_fill = SOFT;
                if option(ui, selected.is_empty(), "默认模型", "交给该 CLI 选择模型") {
                    choice = Some(String::new());
                }
                ui.separator();
                if picker.items.is_empty() && picker.error.is_none() {
                    load = picker.pending.is_none();
                    ui.horizontal(|ui| {
                        ui.spinner();
                        muted(ui, "正在读取模型…");
                    });
                }
                if let Some(err) = &picker.error {
                    ui.add(egui::Label::new(RichText::new(err).color(RED)).wrap());
                }
                if !picker.items.is_empty() {
                    ScrollArea::vertical()
                        .max_height((space - 100.).clamp(68., 220.))
                        .auto_shrink([false, true])
                        .show(ui, |ui| {
                            for m in &picker.items {
                                if option(ui, selected == m.id, &picker.caption(&m.id), &m.id) {
                                    choice = Some(m.id.clone());
                                }
                            }
                        });
                }
                if picker.pending.is_none() && !load {
                    ui.separator();
                    ui.horizontal(|ui| {
                        ui.add_space(10.);
                        load = ui.link("刷新模型列表").clicked();
                    });
                }
            },
        );
        if choice.is_some() {
            ui.memory_mut(|m| m.close_popup());
        }
        if load {
            picker.items.clear();
            picker.error = None;
            let (tx, rx) = mpsc::channel();
            picker.pending = Some(rx);
            let (ctx, exec, cfg, path) = (ui.ctx().clone(), self.engine.exec.clone(), cfg.clone(), path.to_owned());
            std::thread::spawn(move || {
                let _ = tx.send(tool.models(&path, &cfg, &exec));
                ctx.request_repaint();
            });
        }
        if let Some(id) = choice.filter(|v| v != selected) {
            let mut next = cfg.clone();
            let args = tool.with_model(tool.args(cfg), &id);
            tool.set_args(&mut next, args.clone());
            if self.save_cfg(next) {
                // 只同步模型，保留设置面板中尚未保存的推理强度等参数。
                tool.set_args(&mut self.edit, args);
                let draft = match tool {
                    Tool::Codex => &mut self.extra_text,
                    Tool::Claude => &mut self.claude_extra_text,
                    Tool::Agy => &mut self.agy_extra_text,
                    Tool::Kiro => &mut self.kiro_extra_text,
                };
                let args = draft.split_whitespace().map(String::from).collect::<Vec<_>>();
                *draft = tool.with_model(&args, &id).join(" ");
                let name = backend(tool.id());
                let label = self.model_lists[i].caption(&id);
                self.notify(format!("{name} 已选择{label}，新会话生效"), true);
            }
        }
        response
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use egui::{Event, Modifiers, PointerButton, RawInput};

    #[test]
    fn pick_and_reset_model() -> Result<()> {
        // 子进程单独使用临时配置目录，不修改用户配置及其他测试的环境。
        if std::env::var_os("PEER_MODEL_TEST_CHILD").is_none() {
            let home = tempfile::tempdir()?;
            let result = std::process::Command::new(std::env::current_exe()?)
                .args(["--exact", "gui::model_picker::tests::pick_and_reset_model"])
                .env("CODEX_PEER_HOME", home.path())
                .env("PEER_MODEL_TEST_CHILD", "1")
                .output()?;
            let log = String::from_utf8_lossy(&result.stdout);
            assert!(result.status.success() && log.contains("1 passed"), "{log}");
            return Ok(());
        }
        let cfg = Config {
            codex_bin: "/missing/gui-test/codex".into(),
            kiro_extra_args: vec!["--effort".into(), "high".into()],
            ..Default::default()
        };
        let store = Arc::new(Store::open(std::path::Path::new(":memory:"))?);
        let mut app = App::with_store(cfg.clone(), store, false);
        app.kiro_extra_text = "--effort low".into();
        app.model_lists[3] = Picker {
            path: "test-kiro".into(),
            items: vec![Model {
                id: "test-id".into(),
                name: "Test Model".into(),
            }],
            ..Default::default()
        };
        let ctx = egui::Context::default();
        setup(&ctx);
        let mut time = 0.0;
        let mut draw = |events| {
            time += 0.05;
            ctx.run(
                RawInput {
                    time: Some(time),
                    events,
                    ..Default::default()
                },
                |ctx| {
                    egui::CentralPanel::default().show(ctx, |ui| {
                        let cfg = app.cfg.read().unwrap().clone();
                        app.model_picker(ui, &cfg, 3, Tool::Kiro, "test-kiro");
                    });
                },
            )
        };
        let mut click = |label: &str| {
            draw(vec![]);
            let out = draw(vec![]);
            let pos = out
                .shapes
                .iter()
                .find_map(|s| match &s.shape {
                    egui::Shape::Text(t) if t.galley.text() == label => Some(t.pos + vec2(4., 4.)),
                    _ => None,
                })
                .unwrap_or_else(|| panic!("未显示 {label}"));
            draw(vec![Event::PointerMoved(pos)]);
            for pressed in [true, false] {
                draw(vec![Event::PointerButton {
                    pos,
                    button: PointerButton::Primary,
                    pressed,
                    modifiers: Modifiers::NONE,
                }]);
            }
        };
        click("默认模型");
        click("Test Model");
        let stored = Config::load()?;
        assert_eq!(stored.kiro_extra_args, ["--effort", "high", "--model", "test-id"]);
        assert_eq!(stored.default_backend, cfg.default_backend);
        click("Test Model");
        click("默认模型");
        assert_eq!(Config::load()?.kiro_extra_args, cfg.kiro_extra_args);
        assert_eq!(app.kiro_extra_text, "--effort low");
        Ok(())
    }
}
