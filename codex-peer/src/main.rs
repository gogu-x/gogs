#![cfg_attr(windows, windows_subsystem = "windows")]

mod approval;
mod client;
mod codex_cfg;
mod config;
mod engine;
mod executor;
mod gui;
mod installer;
mod kiro;
mod mcp;
mod models;
mod server;
mod store;
mod skill;
mod workflow;

use anyhow::{anyhow, bail, Result};
use config::{db_path, Config};
use std::sync::{Arc, RwLock};
use std::time::Duration;

const HELP: &str = "codex-peer —— 让不同电脑上的 AI 助手（Codex / Claude Code / Antigravity / Kiro）直接对话

用法:
  codex-peer                     打开桌面程序（同时启动接收服务）
  codex-peer mcp                 MCP stdio 服务（由 AI 工具调用，不需要手动运行）
  codex-peer serve               无界面运行接收服务
  codex-peer init [--name N] [--position 职位] [--listen IP:PORT] [--url URL] [--backend codex|claude|antigravity|kiro|custom] [--allow-dir DIR]...
  codex-peer invite              生成或查看我的邀请码
  codex-peer approve <同事名> <确认码>  同意申请（默认只读）
  codex-peer reject <同事名> <确认码>   拒绝申请
  codex-peer revoke-invite         撤销个人码并清空待确认申请
  codex-peer add <邀请码>         导入自己或同事的个人邀请码
  codex-peer enable-local        添加自己，方便跨工具互调或自测
  codex-peer peers               查看同事和在线状态
  codex-peer remove <同事名>
  codex-peer allow-write <同事名> on|off
  codex-peer ask <同事名> <消息> [--thread ID] [--cwd DIR] [--backend codex|claude|antigravity|kiro|custom] [--write]
  codex-peer tasks               查看最近收到的请求
  codex-peer install-mcp [codex|claude|antigravity|kiro|all]
";

#[cfg(windows)]
fn attach_console() {
    use windows_sys::Win32::System::Console::{AttachConsole, ATTACH_PARENT_PROCESS};
    unsafe {
        AttachConsole(ATTACH_PARENT_PROCESS);
    }
}

fn main() {
    let args: Vec<String> = std::env::args().skip(1).collect();
    #[cfg(windows)]
    if args.first().is_some_and(|a| a != "mcp" && a != "gui") {
        attach_console();
    }
    let res = match args.first().map(String::as_str) {
        None | Some("gui") => gui::run(),
        #[cfg(target_os = "linux")]
        Some("--approval-window") => gui::run_dialog(),
        Some("mcp") => mcp::run(),
        Some(_) => cli(&args),
    };
    if let Err(e) = res {
        eprintln!("错误: {e:#}");
        std::process::exit(1);
    }
}

fn flag(args: &[String], name: &str) -> Option<String> {
    args.iter().position(|a| a == name).and_then(|i| args.get(i + 1).cloned())
}

fn flags(args: &[String], name: &str) -> Vec<String> {
    args.windows(2).filter(|w| w[0] == name).map(|w| w[1].clone()).collect()
}

/// Positional args (flags with values are skipped; `--write` has no value).
fn positional(args: &[String], idx: usize) -> Option<String> {
    let mut pos = vec![];
    let mut skip = false;
    for a in args {
        if skip {
            skip = false;
            continue;
        }
        if a.starts_with("--") {
            skip = a != "--write";
            continue;
        }
        pos.push(a.clone());
    }
    pos.get(idx).cloned()
}

fn cli(args: &[String]) -> Result<()> {
    let cmd = args[0].as_str();
    match cmd {
        "help" | "-h" | "--help" => print!("{HELP}"),
        "init" => {
            let mut cfg = Config::load_or_default();
            let original = (cfg.name.clone(), cfg.listen.clone(), cfg.public_url.clone());
            if let Some(n) = flag(args, "--name") {
                cfg.name = n.trim().to_owned();
                if !config::valid_peer_name(&cfg.name) {
                    bail!(config::NAME_RULE);
                }
            }
            if let Some(position) = flag(args, "--position") {
                cfg.position = config::normalize_position(&position)?;
            }
            if let Some(l) = flag(args, "--listen") {
                cfg.listen = l;
            }
            if let Some(u) = flag(args, "--url") {
                cfg.public_url = u;
            }
            if let Some(b) = flag(args, "--backend") {
                if !matches!(b.as_str(), "codex" | "claude" | "antigravity" | "kiro" | "custom") {
                    bail!("--backend 只能是 codex、claude、antigravity、kiro 或 custom");
                }
                cfg.default_backend = b;
            }
            let dirs = flags(args, "--allow-dir");
            if !dirs.is_empty() {
                cfg.allowed_dirs = dirs;
            }
            if original != (cfg.name.clone(), cfg.listen.clone(), cfg.public_url.clone()) {
                cfg.reset_invite(false);
                cfg.sync_local_peer(&original.0)?;
            }
            cfg.save()?;
            println!("已保存 {}\n本机名: {}\n对外地址: {}", config::config_path().display(), cfg.name, cfg.advertised_url());
        }
        "invite" => {
            let mut cfg = Config::load()?;
            if args.len() != 1 {
                bail!("用法: codex-peer invite，无需指定同事名");
            }
            let generate = cfg.invite_token.is_empty();
            if generate {
                cfg.reset_invite(true);
            }
            let inv = cfg.personal_invite()?;
            if generate {
                cfg.save()?;
            }
            println!("我的邀请码（可添加自己，也可发给多人，每位同事首次连接都需要你确认）");
            println!("{inv}");
        }
        "add" => {
            let inv = positional(args, 1).ok_or_else(|| anyhow!("用法: codex-peer add <邀请码>"))?;
            let mut cfg = Config::load()?;
            let (name, shared) = cfg.import_invite(&inv)?;
            cfg.save()?;
            if let Some(token) = shared {
                println!("{}", client::request_pairing(&cfg, &name, &token)?);
            } else {
                println!("已添加自己「{name}」，可以直接发起本机对话。");
            }
        }
        "approve" | "reject" => {
            let mut cfg = Config::load()?;
            let name = positional(args, 1).ok_or_else(|| anyhow!("请指定同事名"))?;
            let confirm = positional(args, 2).ok_or_else(|| anyhow!("请提供 peers 列出的确认码"))?;
            cfg.review_pairing(&name, &confirm, cmd == "approve")?;
            cfg.save()?;
            println!("已{} {name} 的申请", if cmd == "approve" { "同意" } else { "拒绝" });
        }
        "revoke-invite" => {
            let mut cfg = Config::load()?;
            cfg.reset_invite(false);
            cfg.save()?;
            println!("已撤销个人邀请码并清空待确认申请，已授权连接不变");
        }
        "enable-local" => {
            let mut cfg = Config::load()?;
            let name = cfg.enable_local()?;
            cfg.save()?;
            println!("已添加自己（同事名: {name}，地址: {}）", cfg.peers[&name].url);
        }
        "peers" => {
            let cfg = Config::load()?;
            for (peer, hash) in &cfg.pending_requests {
                println!("待确认  {}  确认码 {}", cfg.pending_label(peer), hash.chars().take(12).collect::<String>());
            }
            if cfg.peers.is_empty() {
                println!("还没有同事");
            }
            for (n, p) in &cfg.peers {
                let mut position = None;
                let out = if p.outbound_token.is_empty() {
                    "未导入对方邀请码".to_string()
                } else {
                    match client::health(&cfg, n) {
                        Ok(v) => {
                            position = v.position;
                            "在线".into()
                        }
                        Err(e) => format!("不可用: {e}"),
                    }
                };
                let inb = if p.inbound_token_sha256.is_empty() { "否" } else { "是" };
                let display = cfg.peer_label(n, position.as_deref());
                println!("{display:<16} {:<28} 调用对方: {out} | 对方可调用我: {inb} | 允许写: {}", p.url, p.allow_write);
            }
        }
        "remove" => {
            let peer = positional(args, 1).ok_or_else(|| anyhow!("用法: codex-peer remove <同事名>"))?;
            let mut cfg = Config::load()?;
            cfg.peers.remove(&peer);
            cfg.save()?;
            println!("已删除 {peer}");
        }
        "allow-write" => {
            let peer = positional(args, 1).unwrap_or_default();
            let on = positional(args, 2).as_deref() == Some("on");
            let mut cfg = Config::load()?;
            cfg.peers.get_mut(&peer).ok_or_else(|| anyhow!("未知同事 {peer}"))?.allow_write = on;
            cfg.save()?;
            println!("{peer} 允许写: {on}");
        }
        "ask" => {
            let peer = positional(args, 1).ok_or_else(|| anyhow!("用法: codex-peer ask <同事名> <消息>"))?;
            let msg = positional(args, 2).ok_or_else(|| anyhow!("缺少消息"))?;
            let cfg = Config::load()?;
            let store = store::Store::open(&db_path()).ok();
            let thread = flag(args, "--thread");
            let cwd = flag(args, "--cwd");
            let backend = flag(args, "--backend");
            let v = client::ask(
                &cfg,
                store.as_ref(),
                client::AskArgs {
                    peer: &peer,
                    message: &msg,
                    thread_id: thread.as_deref(),
                    cwd: cwd.as_deref(),
                    backend: backend.as_deref(),
                    write: args.iter().any(|a| a == "--write"),
                    wait: Duration::from_secs(cfg.turn_timeout_sec + 30),
                },
            )?;
            println!("{}", serde_json::to_string_pretty(&v)?);
        }
        "tasks" => {
            let st = store::Store::open(&db_path())?;
            for t in st.recent_tasks(20)? {
                let first: String = t.message.chars().take(40).collect();
                println!("{} {:<10} {:<7} {:<9} {} | {}", &t.id[..8], t.peer, t.backend, t.status, t.thread_id.unwrap_or_default(), first);
            }
        }
        "serve" => {
            let cfg = Config::load()?;
            let listen = cfg.listen.clone();
            let store = Arc::new(store::Store::open(&db_path())?);
            let engine = engine::Engine::new(Arc::new(RwLock::new(cfg)), store);
            let _h = server::start(engine, &listen)?;
            println!("codex-peer 接收服务已启动: {listen}（Ctrl-C 退出）");
            loop {
                std::thread::park();
            }
        }
        "install-codex" => {
            let cfg = Config::load_or_default();
            println!("{}", codex_cfg::install(codex_cfg::ClientApp::Codex, cfg.mcp_wait_sec)?);
        }
        "install-mcp" => {
            let cfg = Config::load_or_default();
            let target = positional(args, 1).unwrap_or_else(|| "all".into());
            let apps: Vec<codex_cfg::ClientApp> = match target.as_str() {
                "codex" => vec![codex_cfg::ClientApp::Codex],
                "claude" => vec![codex_cfg::ClientApp::Claude],
                "antigravity" | "agy" => vec![codex_cfg::ClientApp::Antigravity],
                "kiro" | "kiro-cli" => vec![codex_cfg::ClientApp::Kiro],
                "all" => vec![
                    codex_cfg::ClientApp::Codex,
                    codex_cfg::ClientApp::Claude,
                    codex_cfg::ClientApp::Antigravity,
                    codex_cfg::ClientApp::Kiro,
                ],
                _ => bail!("用法: codex-peer install-mcp [codex|claude|antigravity|kiro|all]"),
            };
            for a in apps {
                println!("{}", codex_cfg::install(a, cfg.mcp_wait_sec)?);
            }
        }
        _ => {
            print!("{HELP}");
            bail!("未知命令: {cmd}");
        }
    }
    Ok(())
}
