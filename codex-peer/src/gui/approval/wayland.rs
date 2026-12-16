//! Wayland 可暂停被遮挡窗口的帧回调。独立事件循环通过匿名管道接收一条申请，
//! 主进程只认该子进程的答复，并再次核对队首 ID、超时和本轮授权。
use super::*;
use crate::approval::Hub;
use anyhow::Context as _;
use std::io::{BufRead, Read, Write};
use std::process::{Command, Stdio};

#[derive(serde::Serialize, serde::Deserialize)]
struct Dialog {
    task: Task,
    label: String,
    detail: String,
    command_preview: Option<String>,
    reason: String,
    turn_scope: bool,
    remaining: Duration,
    count: usize,
}

pub(in crate::gui) fn listen(engine: &Arc<Engine>) {
    let (tx, rx) = std::sync::mpsc::sync_channel(1);
    engine.approvals.attach_desktop(tx);
    let weak = Arc::downgrade(engine);
    std::thread::spawn(move || {
        while rx.recv().is_ok() {
            let Some(engine) = weak.upgrade() else { break };
            let hub = &engine.approvals;
            while let Some((p, count)) = hub.front() {
                let decision = display(hub, &p, count);
                if !hub.front().is_some_and(|(front, _)| front.id == p.id) {
                    continue;
                }
                match decision {
                    Ok(Action::Decide(choice)) => hub.decide(p.id, choice),
                    Ok(Action::Cancel) => {
                        engine.cancel(&p.task.id);
                    }
                    Err(err) => {
                        // 窗口故障不能代替用户作决定。保留原 ID 和截止时间，改由主窗口处理。
                        if hub.fallback_to_main(p.id) {
                            let _ = engine.store.log_approval(
                                &p.task.id,
                                "审批窗口",
                                &format!("{err}，转到主窗口等待确认"),
                            );
                            if engine.cfg.read().unwrap().desktop_notify {
                                crate::executor::send_notification(
                                    "Codex Peer · 弹框不可用",
                                    "请打开 Codex Peer 主窗口处理待审批的请求。",
                                );
                            }
                        }
                    }
                }
                // 等待主窗口审批、任务取消或超时清理，避免重复拉起同一条申请。
                while hub.front().is_some_and(|(front, _)| front.id == p.id) {
                    std::thread::sleep(Duration::from_millis(80));
                }
            }
        }
    });
}

fn display(hub: &Hub, p: &Prompt, count: usize) -> Result<Action> {
    let dialog = Dialog {
        task: (*p.task).clone(),
        label: p.label.clone(),
        detail: p.detail.clone(),
        command_preview: p.command_preview.clone(),
        reason: p.reason.clone(),
        turn_scope: p.turn_scope,
        remaining: p.deadline.saturating_duration_since(Instant::now()),
        count,
    };
    let data = serde_json::to_vec(&dialog).context("无法准备审批请求")?;
    // deb 升级会替换正在运行的二进制，current_exe() 此时可能返回带 (deleted) 的失效路径。
    // 从当前进程的可执行文件启动，保证弹框和接收端始终使用同一版本的管道协议。
    let mut child = Command::new("/proc/self/exe")
        .arg("--approval-window")
        .env_remove("XDG_ACTIVATION_TOKEN")
        .env_remove("DESKTOP_STARTUP_ID")
        .stdin(Stdio::piped())
        .stdout(Stdio::piped())
        .spawn()
        .context("无法启动独立弹框")?;
    let mut pipe = child.stdin.take().unwrap();
    if pipe.write_all(&data).and_then(|_| pipe.write_all(b"\n")).is_err() {
        let _ = child.kill();
        let _ = child.wait();
        anyhow::bail!("无法发送审批请求");
    }
    loop {
        if !hub.front().is_some_and(|(front, _)| front.id == p.id) || Instant::now() >= p.deadline {
            let _ = child.kill();
            let _ = child.wait();
            anyhow::bail!("审批已结束");
        }
        if let Some(status) = child.try_wait().context("无法读取弹框状态")? {
            anyhow::ensure!(status.success(), "独立弹框异常退出（{status}）");
            let mut answer = String::new();
            child
                .stdout
                .take()
                .unwrap()
                .take(32)
                .read_to_string(&mut answer)
                .context("无法读取弹框答复")?;
            return parse_answer(answer.trim(), p.turn_scope);
        }
        std::thread::sleep(Duration::from_millis(80));
    }
}

fn parse_answer(answer: &str, turn_scope: bool) -> Result<Action> {
    Ok(match answer {
        "once" => Action::Decide(Decision::Once),
        "same" if !turn_scope => Action::Decide(Decision::Same),
        "deny" => Action::Decide(Decision::Deny),
        "closed" => Action::Decide(Decision::Closed),
        "escape" => Action::Decide(Decision::Escape),
        "cancel" => Action::Cancel,
        _ => anyhow::bail!("未收到有效的弹框答复"),
    })
}

struct Window {
    prompt: Prompt,
    count: usize,
    answered: bool,
}
impl eframe::App for Window {
    fn clear_color(&self, _visuals: &egui::Visuals) -> [f32; 4] {
        [0.; 4]
    }

    fn update(&mut self, ctx: &egui::Context, _frame: &mut eframe::Frame) {
        if self.answered {
            return;
        }
        if Instant::now() >= self.prompt.deadline {
            ctx.send_viewport_cmd(egui::ViewportCommand::Close);
            return;
        }
        ctx.request_repaint_after(Duration::from_secs(1));
        let action = approval_popup(ctx, &self.prompt, self.count);
        if let Some(action) = action {
            self.answered = true;
            println!(
                "{}",
                match action {
                    Action::Decide(Decision::Once) => "once",
                    Action::Decide(Decision::Same) => "same",
                    Action::Decide(Decision::Deny) => "deny",
                    Action::Decide(Decision::Closed) => "closed",
                    Action::Decide(Decision::Escape) => "escape",
                    Action::Cancel => "cancel",
                }
            );
            ctx.send_viewport_cmd(egui::ViewportCommand::Close);
        }
    }
}

// 子窗口只显示请求，不打开配置、数据库或接收服务。父进程退出时管道会关闭。
pub fn run_dialog() -> Result<()> {
    let mut line = String::new();
    std::io::stdin().lock().read_line(&mut line)?;
    let dialog: Dialog = serde_json::from_str(&line)?;
    let prompt = Prompt {
        id: uuid::Uuid::nil(),
        task: Arc::new(dialog.task),
        label: dialog.label,
        detail: dialog.detail,
        command_preview: dialog.command_preview,
        reason: dialog.reason,
        turn_scope: dialog.turn_scope,
        deadline: Instant::now() + dialog.remaining.min(Duration::from_secs(600)),
    };
    let opts = eframe::NativeOptions {
        viewport: window_builder(),
        ..Default::default()
    };
    eframe::run_native(
        "codex-peer-approval",
        opts,
        Box::new(move |cc| {
            load_cjk_font(&cc.egui_ctx);
            setup(&cc.egui_ctx);
            let ctx = cc.egui_ctx.clone();
            std::thread::spawn(move || {
                let _ = std::io::stdin().read(&mut [0u8; 1]);
                ctx.send_viewport_cmd(egui::ViewportCommand::Close);
            });
            Ok(Box::new(Window {
                prompt,
                count: dialog.count,
                answered: false,
            }))
        }),
    )
    .map_err(|err| anyhow::anyhow!("启动审批窗口失败: {err}"))
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn only_explicit_responses_are_decisions() {
        for answer in ["", "failure", "once\ndeny"] {
            assert!(parse_answer(answer, false).is_err());
        }
        assert!(parse_answer("same", true).is_err());
        for (answer, expected) in [
            ("deny", Decision::Deny),
            ("closed", Decision::Closed),
            ("escape", Decision::Escape),
            ("once", Decision::Once),
            ("same", Decision::Same),
        ] {
            assert!(matches!(parse_answer(answer,false), Ok(Action::Decide(d)) if d == expected));
        }
    }
}
