//! Wayland 的备用窗口装饰使用固定深色。自己绘制浅色标题栏，移动和缩放仍交给桌面处理。
use super::*;
use egui::{pos2, CursorIcon, PointerButton, Rect, ResizeDirection, Sense, ViewportCommand};

pub(super) fn custom_frame() -> bool {
    cfg!(target_os = "linux") && std::env::var_os("WAYLAND_DISPLAY").is_some_and(|v| !v.is_empty())
}

pub(super) const HEIGHT: f32 = 48.;
const EDGE: f32 = 5.;
const BUTTON: f32 = 40.;

pub(super) fn title_bar(ctx: &egui::Context) {
    let maximized = ctx.input(|i| i.viewport().maximized.unwrap_or(false));
    egui::TopBottomPanel::top("window_controls")
        .exact_height(HEIGHT)
        .resizable(false)
        .frame(Frame::NONE.fill(Color32::from_gray(239)))
        .show(ctx, |ui| {
            let rect = ui.max_rect();
            let p = ui.painter();
            p.hline(rect.x_range(), rect.bottom() - 0.5, (1., Color32::from_gray(204)));
            let edge = if maximized { 0. } else { EDGE };
            let mut bar = rect;
            bar.min += vec2(edge, edge);
            bar.max.x -= BUTTON * 3. + edge;
            app_title(p, rect.left_center() + vec2(26., 0.), true);
            let drag = ui.interact(bar, ui.id().with("move"), Sense::click_and_drag());
            if drag.double_clicked() {
                ctx.send_viewport_cmd(ViewportCommand::Maximized(!maximized));
            } else if drag.drag_started_by(PointerButton::Primary) {
                ctx.send_viewport_cmd(ViewportCommand::StartDrag);
            }
            for (index, (name, cmd)) in [
                ("最小化", ViewportCommand::Minimized(true)),
                (if maximized { "还原" } else { "最大化" }, ViewportCommand::Maximized(!maximized)),
                ("关闭", ViewportCommand::Close),
            ]
            .into_iter()
            .enumerate()
            {
                let x = bar.right() + BUTTON * index as f32;
                let bounds = Rect::from_min_max(pos2(x, bar.top()), pos2(x + BUTTON, rect.bottom()));
                let r = ui.interact(bounds, ui.id().with(index), Sense::click()).on_hover_text(name);
                let c = pos2(bounds.center().x, rect.center().y);
                let hot = r.hovered() || r.has_focus();
                let fill = match (hot, index) {
                    (true, 2) => RED,
                    (true, _) => Color32::from_gray(215),
                    _ => Color32::from_gray(230),
                };
                p.circle_filled(c, 12., fill);
                let stroke = (1.25, if hot && index == 2 { Color32::WHITE } else { Color32::from_gray(75) });
                match index {
                    0 => {
                        p.line_segment([c + vec2(-4., 2.), c + vec2(4., 2.)], stroke);
                    }
                    1 if maximized => {
                        p.rect_stroke(
                            Rect::from_center_size(c + vec2(2., -2.), vec2(6., 6.)),
                            1.,
                            stroke,
                            egui::StrokeKind::Middle,
                        );
                        p.rect(
                            Rect::from_center_size(c + vec2(-1., 1.), vec2(6., 6.)),
                            1.,
                            fill,
                            stroke,
                            egui::StrokeKind::Middle,
                        );
                    }
                    1 => {
                        p.rect_stroke(Rect::from_center_size(c, vec2(7., 7.)), 1., stroke, egui::StrokeKind::Middle);
                    }
                    _ => {
                        for y in [-3.5, 3.5] {
                            p.line_segment([c + vec2(-3.5, y), c + vec2(3.5, -y)], stroke);
                        }
                    }
                }
                if r.clicked() {
                    ctx.send_viewport_cmd(cmd);
                }
            }
        });
}

pub(super) fn resize_edges(ctx: &egui::Context) {
    let (pos, pressed) = ctx.input(|i| {
        let v = i.viewport();
        let fixed = v.maximized.unwrap_or(false) || v.fullscreen.unwrap_or(false);
        (if fixed { None } else { i.pointer.hover_pos() }, i.pointer.primary_pressed())
    });
    let Some(pos) = pos else {
        return;
    };
    let r = ctx.screen_rect();
    let x = if pos.x < r.left() + EDGE {
        -1
    } else if pos.x > r.right() - EDGE {
        1
    } else {
        0
    };
    let y = if pos.y < r.top() + EDGE {
        -1
    } else if pos.y > r.bottom() - EDGE {
        1
    } else {
        0
    };
    use ResizeDirection::*;
    let (direction, cursor) = match (x, y) {
        (-1, -1) => (NorthWest, CursorIcon::ResizeNwSe),
        (1, -1) => (NorthEast, CursorIcon::ResizeNeSw),
        (-1, 1) => (SouthWest, CursorIcon::ResizeNeSw),
        (1, 1) => (SouthEast, CursorIcon::ResizeNwSe),
        (-1, 0) => (West, CursorIcon::ResizeHorizontal),
        (1, 0) => (East, CursorIcon::ResizeHorizontal),
        (0, -1) => (North, CursorIcon::ResizeVertical),
        (0, 1) => (South, CursorIcon::ResizeVertical),
        _ => return,
    };
    ctx.set_cursor_icon(cursor);
    if pressed {
        ctx.send_viewport_cmd(ViewportCommand::BeginResize(direction));
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use egui::{Context, Event, RawInput, ViewportId};

    fn frame(ctx: &Context, events: Vec<Event>, maximized: bool) -> Vec<ViewportCommand> {
        let mut input = RawInput {
            events,
            screen_rect: Some(Rect::from_min_size(egui::Pos2::ZERO, vec2(720., 480.))),
            ..Default::default()
        };
        input.viewports.get_mut(&ViewportId::ROOT).unwrap().maximized = Some(maximized);
        let mut out = ctx.run(input, |ctx| {
            title_bar(ctx);
            resize_edges(ctx);
        });
        out.viewport_output.remove(&ViewportId::ROOT).unwrap().commands
    }
    fn button(pos: egui::Pos2, pressed: bool) -> Event {
        Event::PointerButton { pos, button: PointerButton::Primary, pressed, modifiers: egui::Modifiers::NONE }
    }
    #[test]
    fn window_buttons_send_commands() {
        for (x, maximized, expected) in [
            (604., false, ViewportCommand::Minimized(true)),
            (649., false, ViewportCommand::Maximized(true)),
            (649., true, ViewportCommand::Maximized(false)),
            (692., false, ViewportCommand::Close),
        ] {
            let ctx = Context::default();
            let pos = pos2(x, 21.);
            frame(&ctx, vec![], maximized);
            frame(&ctx, vec![Event::PointerMoved(pos), button(pos, true)], maximized);
            assert!(frame(&ctx, vec![button(pos, false)], maximized).contains(&expected));
        }
    }
    #[test]
    fn drag_and_resize_use_different_commands() {
        let ctx = Context::default();
        let pos = pos2(245., 20.);
        frame(&ctx, vec![], false);
        frame(&ctx, vec![Event::PointerMoved(pos), button(pos, true)], false);
        assert!(frame(&ctx, vec![Event::PointerMoved(pos2(289., 21.))], false).contains(&ViewportCommand::StartDrag));
        let corner = pos2(719., 479.);
        for maximized in [false, true] {
            let ctx = Context::default();
            let out = frame(&ctx, vec![Event::PointerMoved(corner), button(corner, true)], maximized);
            assert_eq!(out.contains(&ViewportCommand::BeginResize(ResizeDirection::SouthEast)), !maximized);
        }
    }
}
