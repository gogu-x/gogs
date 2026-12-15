//! Register codex-peer as an MCP server in local AI clients:
//!   * Codex       (~/.codex/config.toml)
//!   * Claude Code (~/.claude.json)
//!   * Kiro (~/.kiro/settings/mcp.json)
//!   * Antigravity (~/.gemini/config/mcp_config.json)

use crate::executor::codex_home;
use anyhow::{Context, Result};
use serde_json::{json, Value};
use std::path::{Path, PathBuf};

pub const SERVER_NAME: &str = "peer";

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum ClientApp {
    Codex,
    Claude,
    Antigravity,
    Kiro,
}

impl ClientApp {
    pub fn label(self) -> &'static str {
        match self {
            Self::Codex => "Codex",
            Self::Claude => "Claude Code",
            Self::Antigravity => "Antigravity",
            Self::Kiro => "Kiro CLI",
        }
    }

    pub fn config_path(self) -> PathBuf {
        let home = dirs::home_dir().unwrap_or_default();
        match self {
            Self::Codex => codex_home().join("config.toml"),
            Self::Claude => home.join(".claude.json"),
            Self::Kiro => home.join(".kiro/settings/mcp.json"),
            Self::Antigravity => home.join(".gemini").join("config").join("mcp_config.json"),
        }
    }
}

fn current_exe_str() -> Result<String> {
    let exe = std::env::current_exe().context("无法获取程序路径")?;
    let exe = dunce::canonicalize(&exe).unwrap_or(exe);
    Ok(exe.display().to_string())
}

pub fn generic_mcp_json() -> String {
    let exe = current_exe_str().unwrap_or_else(|_| "codex-peer".into());
    serde_json::to_string_pretty(&json!({
        "mcpServers": {
            SERVER_NAME: {
                "command": exe,
                "args": ["mcp"]
            }
        }
    }))
    .unwrap_or_default()
}

pub fn is_installed(app: ClientApp) -> bool {
    let path = app.config_path();
    let Ok(text) = std::fs::read_to_string(&path) else { return false };
    match app {
        ClientApp::Codex => text
            .parse::<toml::Table>()
            .ok()
            .and_then(|t| t.get("mcp_servers").and_then(|m| m.get(SERVER_NAME)).map(|_| ()))
            .is_some(),
        ClientApp::Claude | ClientApp::Antigravity | ClientApp::Kiro => serde_json::from_str::<Value>(&text)
            .ok()
            .and_then(|v| v.get("mcpServers").and_then(|m| m.get(SERVER_NAME)).map(|_| ()))
            .is_some(),
    }
}

fn toml_str(s: &str) -> String {
    toml::Value::String(s.to_string()).to_string()
}

fn install_codex(wait_sec: u64) -> Result<String> {
    let path = ClientApp::Codex.config_path();
    if is_installed(ClientApp::Codex) {
        return Ok(format!("Codex 已存在 [mcp_servers.{SERVER_NAME}]，无需重复添加（{}）", path.display()));
    }
    let exe = current_exe_str()?;
    let old = std::fs::read_to_string(&path).unwrap_or_default();
    if !old.is_empty() {
        std::fs::write(path.with_extension("toml.bak-codex-peer"), &old)?;
    } else if let Some(p) = path.parent() {
        std::fs::create_dir_all(p)?;
    }
    let block = format!(
        "\n# added by codex-peer\n[mcp_servers.{SERVER_NAME}]\ncommand = {}\nargs = [\"mcp\"]\nstartup_timeout_sec = 20\ntool_timeout_sec = {}\n",
        toml_str(&exe),
        wait_sec + 60
    );
    let mut new = old;
    if !new.is_empty() && !new.ends_with('\n') {
        new.push('\n');
    }
    new.push_str(&block);
    new.parse::<toml::Table>().context("写入后配置无法解析，已放弃修改")?;
    std::fs::write(&path, new)?;
    Ok(format!("已注册到 Codex（{}），重启 Codex 后生效", path.display()))
}

fn install_json_mcp(app: ClientApp, path: &Path) -> Result<String> {
    if is_installed(app) {
        return Ok(format!("{} 已存在 mcpServers.{SERVER_NAME}，无需重复添加（{}）", app.label(), path.display()));
    }
    let exe = current_exe_str()?;
    let mut root: Value = if path.exists() {
        let old = std::fs::read_to_string(path).with_context(|| format!("读取 {} 失败", path.display()))?;
        std::fs::write(path.with_extension("json.bak-codex-peer"), &old)?;
        if old.trim().is_empty() {
            json!({})
        } else {
            serde_json::from_str(&old).with_context(|| format!("{} 不是合法 JSON，已放弃修改", path.display()))?
        }
    } else {
        if let Some(p) = path.parent() {
            std::fs::create_dir_all(p)?;
        }
        json!({})
    };
    let obj = root.as_object_mut().context("配置文件顶层不是 JSON 对象")?;
    let servers = obj
        .entry("mcpServers")
        .or_insert_with(|| json!({}))
        .as_object_mut()
        .context("mcpServers 字段不是 JSON 对象")?;
    servers.insert(
        SERVER_NAME.to_string(),
        json!({
            "command": exe,
            "args": ["mcp"]
        }),
    );
    let out = serde_json::to_string_pretty(&root)? + "\n";
    let tmp = path.with_extension("json.tmp-codex-peer");
    std::fs::write(&tmp, out)?;
    std::fs::rename(&tmp, path)?;
    Ok(format!("已注册到 {}（{}），重启后生效", app.label(), path.display()))
}

pub fn install(app: ClientApp, wait_sec: u64) -> Result<String> {
    match app {
        ClientApp::Codex => install_codex(wait_sec),
        ClientApp::Claude | ClientApp::Antigravity | ClientApp::Kiro => install_json_mcp(app, &app.config_path()),
    }
}
