use super::*;
use egui::{vec2, Align2, FontId, Rect, Sense, Stroke};

pub(super) const BG: Color32 = Color32::from_rgb(245, 245, 247);
const NAV_HOVER: Color32 = Color32::from_rgb(236, 236, 240);
const NAV_SELECTED: Color32 = Color32::from_rgb(228, 228, 233);
pub(super) const INK: Color32 = Color32::from_rgb(27, 27, 31);
pub(super) const MUTED: Color32 = Color32::from_rgb(88, 89, 102);
pub(super) const LINE: Color32 = Color32::from_rgb(226, 227, 235);
pub(super) const TEAL: Color32 = Color32::from_rgb(0, 125, 115);
pub(super) const ACCENT: Color32 = Color32::from_rgb(0, 164, 151);
pub(super) const SOFT: Color32 = Color32::from_rgb(230, 247, 245);
pub(super) const GREEN: Color32 = Color32::from_rgb(0, 132, 113);
pub(super) const RED: Color32 = Color32::from_rgb(189, 57, 56);
pub(super) const GOLD: Color32 = Color32::from_rgb(161, 86, 12);
pub(super) const ORANGE: Color32 = Color32::from_rgb(249, 113, 22);

pub(super) fn setup(ctx: &egui::Context) {
    ctx.set_theme(egui::Theme::Light);
    ctx.send_viewport_cmd(egui::ViewportCommand::SetTheme(egui::SystemTheme::Light));
    let mut v = egui::Visuals::light();
    v.panel_fill = Color32::WHITE;
    v.window_fill = Color32::WHITE;
    v.extreme_bg_color = Color32::WHITE;
    v.faint_bg_color = BG;
    v.hyperlink_color = TEAL;
    v.widgets.noninteractive.fg_stroke.color = INK;
    v.widgets.noninteractive.bg_stroke.color = LINE;
    for (widget, fill, edge) in [
        (&mut v.widgets.inactive, Color32::WHITE, LINE),
        (&mut v.widgets.hovered, SOFT, TEAL),
        (&mut v.widgets.active, SOFT, TEAL),
        (&mut v.widgets.open, SOFT, TEAL),
    ] {
        widget.weak_bg_fill = fill;
        widget.bg_fill = fill;
        widget.bg_stroke = Stroke::new(1.0_f32, edge);
        widget.fg_stroke = Stroke::new(1.5_f32, INK);
        widget.corner_radius = 6.0.into();
        widget.expansion = 0.;
    }
    v.selection.bg_fill = Color32::from_rgb(192, 235, 230);
    v.selection.stroke = Stroke::new(1.5_f32, TEAL);
    ctx.set_visuals(v);
    ctx.style_mut(|s| {
        s.spacing.item_spacing = vec2(8., 7.);
        s.spacing.button_padding = vec2(12., 5.);
        s.spacing.interact_size.y = 28.;
        s.spacing.icon_width = 15.;
        s.visuals.interact_cursor = Some(egui::CursorIcon::PointingHand);
        s.spacing.combo_width = 120.;
        s.text_styles.insert(egui::TextStyle::Body, FontId::proportional(14.));
        s.text_styles.insert(egui::TextStyle::Button, FontId::proportional(13.5));
        s.text_styles.insert(egui::TextStyle::Monospace, FontId::monospace(13.));
    });
}
pub(super) fn primary(s: &str) -> egui::Button<'_> {
    egui::Button::new(RichText::new(s).color(Color32::WHITE)).fill(ORANGE).stroke(Stroke::NONE).min_size(vec2(84., 32.))
}
pub(super) fn card(ui: &mut egui::Ui, f: impl FnOnce(&mut egui::Ui)) {
    egui::Frame::NONE.fill(Color32::WHITE).stroke((1., LINE)).corner_radius(10.).inner_margin(14.).show(ui, |ui| {
        ui.set_width(ui.available_width());
        ui.spacing_mut().item_spacing.y = 8.;
        f(ui)
    });
}
pub(super) fn title(ui: &mut egui::Ui, s: &str) {
    ui.label(RichText::new(s).size(15.).strong().color(INK));
}
pub(super) fn muted(ui: &mut egui::Ui, s: impl Into<String>) {
    ui.label(RichText::new(s).size(13.).color(MUTED));
}
pub(super) fn short(ui: &mut egui::Ui, s: &str, width: f32) {
    cell(ui, width, egui::Label::new(s).truncate()).on_hover_text(s);
}
pub(super) fn cell(ui: &mut Ui, width: f32, label: egui::Label) -> egui::Response {
    let w = width.max(24.);
    ui.allocate_ui_with_layout(vec2(w, 22.), egui::Layout::left_to_right(egui::Align::Center), |ui| {
        ui.set_width(w);
        ui.add(label)
    })
    .inner
}
pub(super) fn badge(ui: &mut egui::Ui, label: &str, color: Color32) -> egui::Response {
    let fill = match color {
        GREEN => Color32::from_rgb(224, 247, 239),
        RED => Color32::from_rgb(255, 235, 236),
        GOLD => Color32::from_rgb(255, 244, 220),
        TEAL => SOFT,
        _ => BG,
    };
    egui::Frame::NONE
        .fill(fill)
        .corner_radius(6.)
        .inner_margin(egui::Margin::symmetric(7, 3))
        .show(ui, |ui| ui.label(RichText::new(label).size(13.).color(color)))
        .response
}
pub(super) fn right(ui: &mut egui::Ui, f: impl FnOnce(&mut egui::Ui)) {
    ui.with_layout(egui::Layout::right_to_left(egui::Align::Center), f);
}
pub(super) fn backend(b: &str) -> &str {
    match b {
        "codex" => "Codex",
        "claude" => "Claude Code",
        "antigravity" => "Antigravity",
        "kiro" => "Kiro CLI",
        "custom" => "自定义 CLI",
        "" => "对方默认",
        other => other,
    }
}
pub(super) fn backend_select(ui: &mut egui::Ui, current: &mut String, outbound: bool) {
    egui::ComboBox::from_id_salt("backend").width(126.).selected_text(backend(current)).show_ui(ui, |ui| {
        for name in ["", "codex", "claude", "antigravity", "kiro", "custom"] {
            if outbound || !name.is_empty() {
                ui.selectable_value(current, name.into(), backend(name));
            }
        }
    });
}
pub(super) fn status(ui: &mut egui::Ui, t: &Task) {
    let (label, color) = match t.status.as_str() {
        "done" => ("已完成", GREEN),
        "error" => ("失败", RED),
        "cancelled" => ("已取消", MUTED),
        "waiting_approval" => ("待审批", GOLD),
        "running" => ("执行中", TEAL),
        "waiting_confirmation" => ("待确认", GOLD),
        "blocked" => ("待处理", RED),
        _ => ("排队中", GOLD),
    };
    badge(ui, label, color);
}

const SIDEBAR_WIDTH: f32 = 200.;

pub(super) fn app_title(p: &egui::Painter, c: egui::Pos2, show_name: bool) {
    if show_name {
        p.text(c + vec2(19., 0.), Align2::LEFT_CENTER, APP_NAME, FontId::proportional(15.5), INK);
    }
    for i in 0..12 {
        let t = i as f32 * std::f32::consts::TAU / 12.;
        let dir = vec2(t.cos(), t.sin());
        p.line_segment([c + dir * 3., c + dir * 9.5], (2.4, if (4..=6).contains(&i) { ACCENT } else { ORANGE }));
    }
}
pub(super) fn icon(p: &egui::Painter, c: egui::Pos2, tab: Tab, col: Color32) {
    let s = Stroke::new(1.3_f32, col);
    let rect = |x, y, w, h| {
        p.rect_stroke(Rect::from_center_size(c + vec2(x, y), vec2(w, h)), 2., s, egui::StrokeKind::Middle);
    };
    match tab {
        Tab::Overview => {
            for x in [-5., 5.] {
                for y in [-5., 5.] {
                    rect(x, y, 6.5, 6.5)
                }
            }
        }
        Tab::Peers => {
            for x in [-4., 5.] {
                p.circle_stroke(c + vec2(x, -4.), 3., s);
                p.add(egui::Shape::line(
                    vec![
                        c + vec2(x - 4., 7.),
                        c + vec2(x - 4., 4.),
                        c + vec2(x - 2., 2.),
                        c + vec2(x + 2., 2.),
                        c + vec2(x + 4., 4.),
                        c + vec2(x + 4., 7.),
                    ],
                    s,
                ));
            }
        }
        Tab::Requests => {
            rect(0., 0., 16., 16.);
            for y in [-3., 2.] {
                p.line_segment([c + vec2(-4., y), c + vec2(4., y)], s);
            }
        }
        Tab::Chat => {
            p.add(egui::Shape::closed_line(
                vec![
                    c + vec2(-8., -7.),
                    c + vec2(8., -7.),
                    c + vec2(8., 5.),
                    c + vec2(-1., 5.),
                    c + vec2(-6., 9.),
                    c + vec2(-6., 5.),
                    c + vec2(-8., 5.),
                ],
                s,
            ));
            for x in [-4., 0., 4.] {
                p.circle_filled(c + vec2(x, -1.), 1., col);
            }
        }
        Tab::Settings => {
            for (x, y) in [(-3., -6.), (4., 0.), (-2., 6.)] {
                p.line_segment([c + vec2(-8., y), c + vec2(8., y)], s);
                p.circle(c + vec2(x, y), 2., Color32::WHITE, s);
            }
        }
    }
}

impl Tab {
    pub(super) fn label(self) -> &'static str {
        match self {
            Self::Overview => "概览",
            Self::Peers => "同事",
            Self::Requests => "收到的请求",
            Self::Chat => "对话",
            Self::Settings => "设置",
        }
    }
}

fn account_row(ui: &mut Ui, name: &str, position: &str, state: &str, color: Color32, compact: bool) {
    let (profile, response) = ui.allocate_exact_size(vec2(ui.available_width(), 40.), Sense::hover());
    response.on_hover_text(format!("{} · {state}", config::display_name(name, position)));
    let p = ui.painter();
    let c = if compact { profile.center() } else { profile.left_center() + vec2(18., 0.) };
    let radius = 14.;
    p.circle_filled(c, radius, Color32::from_rgb(216, 237, 234));
    p.text(c, Align2::CENTER_CENTER, initial(name), FontId::proportional(14.), TEAL);
    p.circle(c + vec2(radius * 0.7, radius * 0.7), 4., color, (1.5, BG));
    if !compact {
        let left = c.x + 22.;
        let width = profile.right() - left - 4.;
        let layout = |value: &str, size, color, max_width| {
            let mut job = egui::text::LayoutJob::simple_singleline(value.to_owned(), FontId::proportional(size), color);
            job.wrap = egui::text::TextWrapping::truncate_at_width(max_width);
            ui.fonts(|f| f.layout_job(job))
        };
        let tag = (!position.is_empty()).then(|| layout(position, 12., TEAL, width * 0.45));
        let reserved = tag.as_ref().map_or(0., |t| t.size().x + 20.);
        let text = layout(name, 13., INK, width - reserved);
        let end = left + text.size().x;
        p.galley(egui::pos2(left, c.y - text.size().y / 2.), text, INK);
        if let Some(tag) = tag {
            let rect = Rect::from_min_size(egui::pos2(end + 8., c.y - 10.), vec2(tag.size().x + 12., 20.));
            p.rect_filled(rect, 5., SOFT);
            p.galley(rect.center() - tag.size() * 0.5, tag, TEAL);
        }
    }
}

fn nav_item(ui: &mut Ui, tab: Tab, selected: bool, compact: bool, pending: usize) -> bool {
    let (r, response) = ui.allocate_exact_size(vec2(ui.available_width(), 32.), Sense::click());
    let p = ui.painter();
    if selected || response.hovered() || response.has_focus() {
        p.rect_filled(r, 6., if selected { NAV_SELECTED } else { NAV_HOVER });
    }
    let c = if compact { r.center() } else { r.left_center() + vec2(18., 0.) };
    icon(p, c, tab, if selected { ORANGE } else { MUTED });
    if !compact {
        p.text(c + vec2(18., 0.), Align2::LEFT_CENTER, tab.label(), FontId::proportional(14.), INK);
    }
    if pending > 0 {
        if compact {
            p.circle_filled(r.right_center() - vec2(5., 10.), 3., ORANGE);
        } else {
            let b = r.right_center() - vec2(18., 0.);
            p.rect_filled(Rect::from_center_size(b, vec2(28., 19.)), 6., SOFT);
            p.text(b, Align2::CENTER_CENTER, pending.to_string(), FontId::proportional(12.), TEAL);
        }
    }
    response.on_hover_text(tab.label()).clicked()
}

impl App {
    pub(super) fn service_state(&self) -> (&'static str, Color32) {
        match (&self.server, &self.server_err) {
            (Some(_), _) => ("接收中", GREEN),
            (_, Some(_)) => ("启动失败", RED),
            _ => ("已停止", MUTED),
        }
    }

    pub(super) fn sidebar(&mut self, ctx: &egui::Context, compact: bool, custom: bool) {
        let cfg = self.cfg.read().unwrap().clone();
        egui::SidePanel::left("navigation")
            .resizable(false)
            .exact_width(if compact { 72. } else { SIDEBAR_WIDTH })
            .show_separator_line(false)
            .frame(Frame::NONE.fill(BG).inner_margin(egui::Margin::symmetric(8, 8)))
            .show(ctx, |ui| {
                ui.spacing_mut().item_spacing.y = 2.;
                let bounds = ui.max_rect().expand(8.);
                ui.painter().vline(bounds.right() - 0.5, bounds.y_range(), (1., LINE));
                if !custom {
                    let (r, _) = ui.allocate_exact_size(vec2(ui.available_width(), 36.), Sense::hover());
                    let c = if compact { r.center() } else { r.left_center() + vec2(18., 0.) };
                    app_title(ui.painter(), c, !compact);
                }
                for tab in [Tab::Overview, Tab::Peers, Tab::Requests, Tab::Chat, Tab::Settings] {
                    let pending = match tab {
                        Tab::Peers => cfg.pending_requests.len(),
                        Tab::Chat => self.progress.pending(),
                        Tab::Requests => self.engine.approvals.front().map_or(0, |(_, n)| n),
                        _ => 0,
                    };
                    if nav_item(ui, tab, self.tab == tab, compact, pending) {
                        self.tab = tab;
                    }
                }
                egui::TopBottomPanel::bottom("nav-footer").frame(Frame::NONE).show_separator_line(false).show_inside(
                    ui,
                    |ui| {
                        ui.separator();
                        let (state, color) = self.service_state();
                        account_row(ui, &cfg.name, &cfg.position, state, color, compact);
                    },
                );
                if !compact && cfg.peers.values().any(|p| !p.outbound_token.is_empty()) {
                    ui.add_space(6.);
                    ui.separator();
                    ui.add_space(5.);
                    ui.horizontal(|ui| {
                        ui.add_space(9.);
                        muted(ui, "快捷对话");
                    });
                    ui.add_space(4.);
                    let health = self.health.lock().unwrap().clone();
                    ScrollArea::vertical().id_salt("shortcuts").show(ui, |ui| {
                        for (name, peer) in &cfg.peers {
                            if peer.outbound_token.is_empty() {
                                continue;
                            }
                            let (r, res) = ui.allocate_exact_size(vec2(ui.available_width(), 30.), Sense::click());
                            let p = ui.painter();
                            if self.tab == Tab::Chat && &self.chat_peer == name {
                                p.rect_filled(r, 6., NAV_SELECTED);
                            } else if res.hovered() {
                                p.rect_filled(r, 6., NAV_HOVER);
                            }
                            let c = r.left_center() + vec2(18., 0.);
                            p.rect_filled(Rect::from_center_size(c, vec2(20., 20.)), 5., Color32::WHITE);
                            p.text(c, Align2::CENTER_CENTER, initial(name), FontId::proportional(12.), MUTED);
                            let mut clip = r;
                            clip.max.x -= 22.;
                            p.with_clip_rect(clip).text(
                                c + vec2(18., 0.),
                                Align2::LEFT_CENTER,
                                name,
                                FontId::proportional(13.5),
                                INK,
                            );
                            let online = health.get(name).is_some_and(Result::is_ok);
                            p.circle_filled(
                                r.right_center() - vec2(13., 0.),
                                3.,
                                if online { ACCENT } else { Color32::from_gray(180) },
                            );
                            if res.on_hover_text(format!("与 {name} 对话")).clicked()
                                && !self.chat_busy.load(Ordering::SeqCst)
                            {
                                self.choose_peer(name);
                                self.tab = Tab::Chat;
                            }
                        }
                    });
                }
            });
    }
}

fn initial(name: &str) -> char {
    name.chars().next().unwrap_or('?').to_ascii_uppercase()
}

pub(super) fn segments(ui: &mut Ui, current: &mut usize, options: &[(&str, Tab)]) {
    let width = (ui.available_width() / options.len() as f32 - 3.).min(110.);
    let (r, _) = ui.allocate_exact_size(vec2(width * options.len() as f32 + 6., 36.), Sense::hover());
    ui.painter().rect_filled(r, 10., Color32::from_rgb(239, 239, 242));
    for (i, (name, symbol)) in options.iter().enumerate() {
        let item = Rect::from_min_size(r.min + vec2(3. + i as f32 * width, 3.), vec2(width, 30.));
        let res = ui.interact(item, ui.id().with(("segment", i)), Sense::click());
        if res.clicked() {
            *current = i;
        }
        let active = *current == i;
        let p = ui.painter();
        if active || res.hovered() || res.has_focus() {
            p.rect_filled(item, 7., if active { Color32::WHITE } else { BG });
        }
        let col = if active { TEAL } else { MUTED };
        let len = p.layout_no_wrap((*name).into(), FontId::proportional(13.5), col).size().x;
        let c = item.center() - vec2(len / 2. + 3., 0.);
        icon(p, c, *symbol, col);
        p.text(c + vec2(15., 0.), Align2::LEFT_CENTER, *name, FontId::proportional(13.5), col);
    }
}

pub(super) fn icon_button(ui: &mut Ui, tab: Tab, label: &str) -> egui::Response {
    let (r, resp) = ui.allocate_exact_size(vec2(30., 30.), Sense::click());
    if resp.hovered() || resp.has_focus() {
        ui.painter().rect_filled(r, 6., NAV_HOVER);
    }
    icon(ui.painter(), r.center(), tab, if resp.hovered() { TEAL } else { MUTED });
    resp.on_hover_text(label)
}

pub(super) fn indicator(ui: &mut Ui, label: &str, color: Color32) -> egui::Response {
    let font = FontId::proportional(13.);
    let galley =
        ui.painter().layout_no_wrap(label.to_owned(), font, if color == TEAL || color == GREEN { INK } else { color });
    let (r, res) = ui.allocate_exact_size(vec2(galley.size().x + 12., 20.), Sense::hover());
    ui.painter().circle_filled(
        r.left_center() + vec2(3., 0.),
        3.,
        if color == TEAL || color == GREEN { ACCENT } else { color },
    );
    ui.painter().galley(r.left_center() + vec2(12., -galley.size().y / 2.), galley, INK);
    res
}

pub(super) enum RowIcon {
    Tool(usize),
    Backend { index: usize, available: bool, running: bool },
    Request,
    Peer,
}

fn tool_icon(p: &egui::Painter, c: egui::Pos2, id: usize) {
    match id {
        0 => {
            p.rect_filled(Rect::from_center_size(c, vec2(22., 18.)), 4., INK);
            p.add(egui::Shape::line(
                vec![c + vec2(-6., -3.), c + vec2(-2., 0.), c + vec2(-6., 3.)],
                (1.6, Color32::WHITE),
            ));
            p.line_segment([c + vec2(0., 3.), c + vec2(6., 3.)], (1.6, Color32::WHITE));
        }
        1 => {
            for i in 0..12 {
                let angle = 0.2 + i as f32 * std::f32::consts::TAU / 12.;
                let v = vec2(angle.cos(), angle.sin());
                p.line_segment([c + v * 1.8, c + v * 9.5], (2.3, Color32::from_rgb(226, 111, 76)));
            }
        }
        2 => {
            let colors = [
                Color32::from_rgb(49, 111, 231),
                Color32::from_rgb(74, 103, 225),
                Color32::from_rgb(162, 75, 204),
                Color32::from_rgb(243, 97, 62),
            ];
            let points = [(-10., 6.), (-5., 1.), (-2., -6.), (1., -7.), (4., -4.), (6., 1.), (10., 6.)];
            for (i, w) in points.windows(2).enumerate() {
                p.line_segment([c + vec2(w[0].0, w[0].1), c + vec2(w[1].0, w[1].1)], (3.4, colors[i * 4 / 6]));
            }
        }
        3 => {
            p.circle_filled(c, 10., Color32::from_rgb(106, 63, 198));
            p.text(c, Align2::CENTER_CENTER, "K", FontId::proportional(15.), Color32::WHITE);
        }
        _ => icon(p, c, Tab::Settings, MUTED),
    }
}

pub(super) fn copy_button(ui: &mut Ui, value: &str) -> egui::Response {
    let (r, res) = ui.allocate_exact_size(vec2(28., 30.), Sense::click());
    let c = r.center();
    let p = ui.painter();
    let stroke = (1.2, if res.hovered() { TEAL } else { MUTED });
    if res.hovered() || res.has_focus() {
        p.rect_filled(r, 6., NAV_HOVER);
    }
    p.rect_stroke(Rect::from_center_size(c + vec2(2., 2.), vec2(10., 12.)), 2., stroke, egui::StrokeKind::Middle);
    p.add(egui::Shape::line(
        vec![
            c + vec2(-6., 4.),
            c + vec2(-7., 3.),
            c + vec2(-7., -7.),
            c + vec2(-6., -8.),
            c + vec2(2., -8.),
            c + vec2(3., -7.),
        ],
        stroke,
    ));
    if res.clicked() {
        copy(ui.ctx(), value);
    }
    res.on_hover_text("复制路径")
}

pub(super) fn list_row(
    ui: &mut Ui,
    active: bool,
    name: &str,
    detail: &str,
    symbol: RowIcon,
    actions: impl FnOnce(&mut Ui),
) -> Rect {
    row_frame(ui, active, name, symbol, |ui| {
        let w = (ui.available_width() - 265.).max(140.);
        ui.allocate_ui_with_layout(vec2(w, 40.), egui::Layout::top_down(egui::Align::Min), |ui| {
            ui.set_width(w);
            ui.spacing_mut().item_spacing.y = 3.;
            ui.add_space(1.);
            ui.add(egui::Label::new(RichText::new(name).size(14.5)).truncate()).on_hover_text(name);
            ui.add(egui::Label::new(RichText::new(detail).size(12.5).color(MUTED)).truncate()).on_hover_text(detail);
        });
        right(ui, actions);
    })
}

pub(super) fn backend_text(ui: &mut Ui, name: &str, detail: &str, picker: impl FnOnce(&mut Ui)) {
    // 为最宽的“取消登录”和复制图标留出空间，路径单独占一行。
    let width = (ui.available_width() - 142.).max(140.);
    ui.allocate_ui_with_layout(vec2(width, 45.), egui::Layout::top_down(egui::Align::Min), |ui| {
        ui.set_width(width);
        ui.spacing_mut().item_spacing.y = 3.;
        ui.spacing_mut().interact_size.y = 25.;
        ui.horizontal(|ui| {
            let label = egui::Label::new(RichText::new(name).size(14.5).color(INK)).truncate();
            cell(ui, 92., label);
            picker(ui);
        });
        ui.add(egui::Label::new(RichText::new(detail).size(12.5).color(MUTED)).truncate()).on_hover_text(detail);
    });
}

pub(super) fn row_frame(
    ui: &mut Ui,
    active: bool,
    name: &str,
    symbol: RowIcon,
    contents: impl FnOnce(&mut Ui),
) -> Rect {
    Frame::NONE
        .corner_radius(10.)
        .fill(if active { SOFT } else { Color32::WHITE })
        .stroke((1., if active { ACCENT } else { LINE }))
        .inner_margin(egui::Margin::symmetric(16, 10))
        .show(ui, |ui| {
            ui.set_width(ui.available_width());
            ui.horizontal(|ui| {
                ui.set_min_height(40.);
                let (r, _) = ui.allocate_exact_size(vec2(32., 32.), Sense::hover());
                ui.painter().rect(r, 8., Color32::WHITE, (1., LINE), egui::StrokeKind::Middle);
                match symbol {
                    RowIcon::Request => icon(ui.painter(), r.center(), Tab::Requests, MUTED),
                    RowIcon::Tool(id) => tool_icon(ui.painter(), r.center(), id),
                    RowIcon::Backend { index, available, running } => {
                        tool_icon(ui.painter(), r.center(), index);
                        let point = r.right_bottom() - vec2(2., 2.);
                        ui.painter().circle(point, 5., if available { ACCENT } else { LINE }, (1.5, Color32::WHITE));
                        let hint = if running { "常驻运行" } else if available { "已就绪" } else { "尚未就绪" };
                        ui.interact(r, ui.id().with("tool-state"), Sense::hover()).on_hover_text(hint);
                    }
                    RowIcon::Peer => {
                        ui.painter().text(
                            r.center(),
                            Align2::CENTER_CENTER,
                            initial(name),
                            FontId::proportional(15.),
                            if active { TEAL } else { MUTED },
                        );
                    }
                }
                ui.add_space(4.);
                contents(ui);
            });
        })
        .response
        .rect
}
