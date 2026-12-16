use super::*;
use crate::approval::{Decision, Prompt};

#[cfg(target_os = "linux")]
pub(super) mod wayland;

const SIZE: [f32; 2] = [480., 232.];
const BUTTON_HEIGHT: f32 = 36.;

fn popup_frame() -> Frame {
    Frame::NONE
        .fill(Color32::WHITE)
        .corner_radius(16.)
        .stroke((1., LINE))
        .inner_margin(16.)
}

fn window_builder() -> egui::ViewportBuilder {
    egui::ViewportBuilder::default()
        .with_title("Codex Peer · 本机权限申请")
        .with_inner_size(SIZE)
        .with_min_inner_size(SIZE)
        .with_max_inner_size(SIZE)
        .with_resizable(false)
        .with_decorations(false)
        .with_transparent(true)
        .with_always_on_top()
        .with_active(false)
        .with_taskbar(false)
        .with_minimize_button(false)
        .with_maximize_button(false)
}

impl App {
    #[cfg(target_os = "linux")]
    pub(super) fn show_inline_approval(&self, ctx: &egui::Context) {
        if let Some((prompt, count)) = self.engine.approvals.inline_front() {
            let action = approval_modal(ctx, &prompt, count);
            apply_action(ctx, self.engine.clone(), &prompt, action);
        }
    }

    pub(super) fn show_approval(&self, ctx: &egui::Context) {
        let Some((prompt, _)) = self.engine.approvals.front() else {
            return;
        };
        // 每条申请有独立的原生窗口 ID，上一条的关闭或点击事件不能落到下一条。
        let id = prompt.id;
        let viewport = egui::ViewportId::from_hash_of(("approval", id));
        let builder = window_builder();
        let engine = Arc::downgrade(&self.engine);
        ctx.show_viewport_deferred(viewport, builder, move |ctx, class| {
            let Some(engine) = engine.upgrade() else { return };
            let Some((prompt, count)) = engine.approvals.front().filter(|(p, _)| p.id == id) else {
                ctx.request_repaint_of(egui::ViewportId::ROOT);
                return;
            };
            ctx.request_repaint_after(Duration::from_secs(1));
            let embedded = class == egui::ViewportClass::Embedded;
            let action = if embedded {
                approval_modal(ctx, &prompt, count)
            } else {
                approval_popup(ctx, &prompt, count)
            };
            apply_action(ctx, engine, &prompt, action);
        });
    }
}

fn approval_modal(ctx: &egui::Context, prompt: &Prompt, count: usize) -> Option<Action> {
    if ctx.input(|i| i.key_pressed(egui::Key::Escape)) {
        return Some(Action::Decide(Decision::Escape));
    }
    let frame = popup_frame();
    egui::Modal::new(egui::Id::new(("approval", prompt.id)))
        .frame(frame)
        .show(ctx, |ui| {
            ui.set_max_size(egui::Vec2::from(SIZE) - frame.total_margin().sum());
            approval_controls(ui, prompt, count, true)
        })
        .inner
}

fn apply_action(ctx: &egui::Context, engine: Arc<Engine>, prompt: &Prompt, action: Option<Action>) {
    match action {
        Some(Action::Cancel) => {
            let task_id = prompt.task.id.clone();
            std::thread::spawn(move || engine.cancel(&task_id));
        }
        Some(Action::Decide(choice)) => engine.approvals.decide(prompt.id, choice),
        None => return,
    }
    ctx.request_repaint_of(egui::ViewportId::ROOT);
}

enum Action {
    Decide(Decision),
    Cancel,
}

fn approval_popup(ctx: &egui::Context, prompt: &Prompt, count: usize) -> Option<Action> {
    if ctx.input(|i| i.viewport().close_requested()) {
        return Some(Action::Decide(Decision::Closed));
    }
    if ctx.input(|i| i.key_pressed(egui::Key::Escape)) {
        return Some(Action::Decide(Decision::Escape));
    }
    egui::CentralPanel::default()
        .frame(popup_frame())
        .show(ctx, |ui| approval_controls(ui, prompt, count, false))
        .inner
}

fn approval_controls(ui: &mut Ui, prompt: &Prompt, count: usize, embedded: bool) -> Option<Action> {
    let task = &prompt.task;
    let remaining = prompt.deadline.saturating_duration_since(Instant::now());
    let mut action = None;
    let details_id = ui.make_persistent_id(("details", prompt.id));
    let mut details = ui.data(|d| d.get_temp::<bool>(details_id).unwrap_or(false));
    ui.spacing_mut().item_spacing = vec2(8., 8.);
    ui.spacing_mut().button_padding = vec2(10., 5.);
    ui.spacing_mut().interact_size.y = 26.;
    ui.style_mut()
        .text_styles
        .insert(egui::TextStyle::Button, egui::FontId::proportional(14.5));
    let header = ui.horizontal(|ui| {
        badge(ui, &prompt.label, GOLD);
        let seconds = remaining.as_secs_f32().ceil() as u64;
        let timer = if count > 1 {
            format!("{count} 项 · {seconds} 秒")
        } else {
            format!("{seconds} 秒")
        };
        right(ui, |ui| {
            muted(ui, timer);
            ui.with_layout(egui::Layout::left_to_right(egui::Align::Center), |ui| {
                ui.add(egui::Label::new(RichText::new(&task.peer).size(16.).strong()).truncate())
                    .on_hover_text(&task.peer);
            });
        });
    });
    if !embedded
        && ui
            .interact(header.response.rect, ui.id().with("move"), egui::Sense::drag())
            .drag_started_by(egui::PointerButton::Primary)
    {
        ui.ctx().send_viewport_cmd(egui::ViewportCommand::StartDrag);
    }
    ui.horizontal(|ui| {
        let access = if task.sandbox == "workspace-write" {
            "可写"
        } else {
            "只读"
        };
        muted(ui, format!("Codex Peer · {} · {access}", backend(&task.backend)));
        if prompt.turn_scope {
            ui.colored_label(GOLD, "本轮内多次有效");
        } else if prompt.command_preview.is_some() {
            ui.colored_label(GOLD, "命令可能写文件或联网");
        }
        right(ui, |ui| {
            if ui.link(if details { "收起详情" } else { "详情" }).clicked() {
                details = !details;
                ui.data_mut(|d| d.insert_temp(details_id, details));
            }
        });
    });
    // 参数和原始任务只在内容区滚动，长文本不能把审批按钮挤出窗口。
    let height = (ui.available_height() - BUTTON_HEIGHT - ui.spacing().item_spacing.y).max(48.);
    Frame::NONE
        .fill(SOFT)
        .corner_radius(10.)
        .inner_margin(12.)
        .show(ui, |ui| {
            ui.set_width(ui.available_width());
            ScrollArea::vertical()
                .id_salt((prompt.id, details))
                .auto_shrink([false, false])
                .max_height(height - 24.)
                .min_scrolled_height(0.)
                .show(ui, |ui| {
                    let text = if details {
                        &prompt.detail
                    } else {
                        prompt.command_preview.as_ref().unwrap_or(&prompt.detail)
                    };
                    ui.add(
                        egui::Label::new(RichText::new(text).monospace().size(15.))
                            .wrap()
                            .selectable(true),
                    );
                    if details || prompt.command_preview.is_none() {
                        ui.add(
                            egui::Label::new(format!("任务目录  {}", task.cwd))
                                .wrap()
                                .selectable(true),
                        );
                    }
                    if details {
                        muted(ui, "请求内容");
                        ui.add(egui::Label::new(&task.message).wrap().selectable(true));
                        if !prompt.reason.is_empty() {
                            muted(ui, "后端说明");
                            ui.add(egui::Label::new(&prompt.reason).wrap().selectable(true));
                        }
                    }
                });
        });
    ui.spacing_mut().interact_size.y = BUTTON_HEIGHT;
    ui.add_enabled_ui(!remaining.is_zero(), |ui| {
        ui.horizontal(|ui| {
            if ui.button(RichText::new("拒绝").color(RED)).clicked() {
                action = Some(Action::Decide(Decision::Deny));
            }
            if ui.button("取消任务").clicked() {
                action = Some(Action::Cancel);
            }
            right(ui, |ui| {
                if ui
                    .add(primary(if prompt.turn_scope {
                        "允许本轮"
                    } else {
                        "仅允许本次"
                    }))
                    .clicked()
                {
                    action = Some(Action::Decide(Decision::Once));
                }
                if !prompt.turn_scope && ui.button("本任务内允许相同操作").clicked() {
                    action = Some(Action::Decide(Decision::Same));
                }
            });
        });
    });
    action
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn compact_dialog_keeps_actions_visible_and_escape_denies() {
        let ctx = egui::Context::default();
        setup(&ctx);
        let prompt = Prompt {
            id: uuid::Uuid::new_v4(),
            task: Arc::new(Task {
                peer: "同事".repeat(100),
                backend: "antigravity".into(),
                sandbox: "read-only".into(),
                message: "请求".repeat(1000),
                ..Default::default()
            }),
            label: "执行命令、网络访问".into(),
            command_preview: Some("git ls-remote origin\n目录  /work".into()),
            detail: "完整参数".repeat(300),
            reason: String::new(),
            turn_scope: false,
            deadline: Instant::now() + Duration::from_secs(180),
        };
        let screen = egui::Rect::from_min_size(egui::Pos2::ZERO, SIZE.into());
        let render = |events| {
            let mut action = None;
            let out = ctx.run(
                egui::RawInput {
                    screen_rect: Some(screen),
                    events,
                    ..Default::default()
                },
                |ctx| {
                    action = approval_popup(ctx, &prompt, 2);
                },
            );
            let labels: HashMap<String, _> = out
                .shapes
                .iter()
                .filter_map(|shape| {
                    if let egui::Shape::Text(t) = &shape.shape {
                        Some((t.galley.text().to_owned(), t.visual_bounding_rect()))
                    } else {
                        None
                    }
                })
                .collect();
            (action, labels)
        };
        let (_, summary) = render(vec![]);
        assert!(summary.contains_key(prompt.command_preview.as_ref().unwrap()));
        assert!(!summary.contains_key(&prompt.detail));
        let pos = summary["详情"].center();
        for pressed in [true, false] {
            let (action, _) = render(vec![
                egui::Event::PointerMoved(pos),
                egui::Event::PointerButton {
                    pos,
                    button: egui::PointerButton::Primary,
                    pressed,
                    modifiers: egui::Modifiers::NONE,
                },
            ]);
            assert!(action.is_none());
        }
        let (_, details) = render(vec![]);
        assert!(details.contains_key(&prompt.detail));
        for label in ["收起详情", "拒绝", "取消任务", "本任务内允许相同操作", "仅允许本次"] {
            assert!(screen.contains_rect(details[label]), "{label} 超出弹框");
        }
        let (action, _) = render(vec![egui::Event::Key {
            key: egui::Key::Escape,
            physical_key: None,
            pressed: true,
            repeat: false,
            modifiers: egui::Modifiers::NONE,
        }]);
        assert!(matches!(action, Some(Action::Decide(Decision::Escape))));
    }
}
