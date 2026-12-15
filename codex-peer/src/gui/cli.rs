use super::*;
use crate::installer::{Tool, TOOLS};
use std::process::{Child, Command, Stdio};
use std::sync::mpsc::{self, Receiver, TryRecvError};

enum Update {
    Progress(String),
    Done(Result<()>),
}

#[derive(Default)]
pub(super) struct CliJob {
    updates: Option<Receiver<Update>>,
    pub(super) progress: String,
    pub(super) error: Option<String>,
    login: Option<Child>,
}

impl CliJob {
    pub(super) fn stop_login(&mut self) {
        if let Some(mut child) = self.login.take() {
            let _ = child.kill();
            let _ = child.wait();
        }
    }

    pub(super) fn installing(&self) -> bool {
        self.updates.is_some()
    }

    pub(super) fn start(&mut self, tool: Tool, ctx: &egui::Context) {
        if self.installing() {
            return;
        }
        self.error = None;
        self.progress = "正在连接下载服务器…".into();
        let (tx, rx) = mpsc::channel();
        self.updates = Some(rx);
        let ctx = ctx.clone();
        std::thread::spawn(move || {
            let result = tool.install(|message| {
                let _ = tx.send(Update::Progress(message));
                ctx.request_repaint();
            });
            let _ = tx.send(Update::Done(result));
            ctx.request_repaint();
        });
    }

    fn poll(&mut self) -> Option<Result<()>> {
        let rx = self.updates.as_ref()?;
        let result = loop {
            match rx.try_recv() {
                Ok(Update::Progress(s)) => self.progress = s,
                Ok(Update::Done(result)) => break result,
                Err(TryRecvError::Empty) => return None,
                Err(_) => break Err(anyhow::anyhow!("下载中断，请重试")),
            }
        };
        self.updates = None;
        self.progress.clear();
        self.error = result.as_ref().err().map(|e| format!("{e:#}"));
        Some(result)
    }

    pub(super) fn login_button(&mut self, ui: &mut Ui, tool: Tool, path: &str) -> egui::Response {
        if self.login.is_some() {
            let button = ui.button("取消登录");
            if button.clicked() {
                self.stop_login();
            }
            return button;
        }
        let button = ui.button("登录").on_hover_text(if tool == Tool::Kiro {
            "打开终端选择 Kiro 登录方式"
        } else {
            "请在浏览器中完成账号授权"
        });
        if button.clicked() {
            self.error = None;
            if tool == Tool::Kiro {
                if let Err(e) = crate::executor::kiro_login(path) {
                    self.error = Some(format!("请在终端运行 {path} login，{e}"));
                }
                return button;
            }
            let mut cmd = Command::new(path);
            #[cfg(windows)]
            {
                use std::os::windows::process::CommandExt;
                cmd.creation_flags(0x0800_0000);
            }
            match cmd
                .args(tool.login_args())
                .stdin(Stdio::null())
                .stdout(Stdio::null())
                .stderr(Stdio::null())
                .spawn()
            {
                Ok(child) => self.login = Some(child),
                Err(e) => self.error = Some(format!("无法启动登录，{e}")),
            }
        }
        button
    }
}

impl App {
    pub(super) fn poll_cli_jobs(&mut self) {
        for (i, tool) in TOOLS.into_iter().enumerate() {
            let name = backend(tool.id());
            if let Some(result) = self.cli_jobs[i].poll() {
                // 丢弃安装前发出的探测，避免旧结果把按钮重新切回安装。
                self.model_lists[i] = Default::default();
                self.tools = None;
                self.probe = None;
                match result {
                    Ok(()) => self.notify(format!("{name} 已安装，首次使用请登录"), true),
                    Err(e) => self.notify(format!("{name} 安装失败，{e}"), false),
                }
            }
            if let Some(child) = &mut self.cli_jobs[i].login {
                let result = child.try_wait();
                if let Ok(None) = result {
                    continue;
                }
                self.cli_jobs[i].login = None;
                if result.is_ok_and(|s| s.is_some_and(|s| s.success())) {
                    if tool == Tool::Codex {
                        let exec = self.engine.exec.clone();
                        std::thread::spawn(move || exec.refresh_after_login());
                    }
                    self.model_lists[i] = Default::default();
                    self.notify(format!("{name} 登录成功"), true);
                } else {
                    self.cli_jobs[i].error = Some(format!(
                        "登录未完成，可在终端运行 {} {}",
                        tool.path().unwrap_or_default().display(),
                        tool.login_args().join(" ")
                    ));
                    self.notify(format!("{name} 登录未完成，请重试"), false);
                }
            }
        }
    }

    // 手动指定的命令失效时，只有用户明确选择才改回默认命令。
    pub(super) fn use_default_command(&mut self, cfg: &Config, tool: Tool) {
        fn field(c: &mut Config, tool: Tool) -> &mut String {
            match tool {
                Tool::Codex => &mut c.codex_bin,
                Tool::Claude => &mut c.claude_bin,
                Tool::Agy => &mut c.agy_bin,
                Tool::Kiro => &mut c.kiro_bin,
            }
        }
        let mut next = cfg.clone();
        *field(&mut next, tool) = tool.command().into();
        if self.save_cfg(next) {
            *field(&mut self.edit, tool) = tool.command().into();
            self.tools = None;
            self.probe = None;
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn progress_and_failure_only_affect_selected_tool() {
        let (tx, rx) = mpsc::channel();
        let mut jobs: [CliJob; TOOLS.len()] = Default::default();
        jobs[1].updates = Some(rx);
        tx.send(Update::Progress("正在下载 35%".into())).unwrap();
        assert!(jobs[1].poll().is_none());
        assert_eq!(jobs[1].progress, "正在下载 35%");
        assert!(jobs[1].installing());
        assert!(!jobs[0].installing() && !jobs[2].installing());
        tx.send(Update::Done(Err(anyhow::anyhow!("校验失败")))).unwrap();
        assert!(jobs[1].poll().unwrap().is_err());
        assert!(!jobs[1].installing());
        assert_eq!(jobs[1].error.as_deref(), Some("校验失败"));
        assert!(jobs[0].error.is_none() && jobs[2].error.is_none());
    }
}
