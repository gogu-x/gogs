//! Config stored at ~/.codex-peer/config.toml (override dir with CODEX_PEER_HOME).

use anyhow::{anyhow, bail, Context, Result};
use base64::{engine::general_purpose::URL_SAFE_NO_PAD, Engine as _};
use rand::RngCore;
use serde::{Deserialize, Serialize};
use sha2::{Digest, Sha256};
use std::collections::BTreeMap;
use std::path::{Path, PathBuf};

#[derive(Debug, Clone, Serialize, Deserialize, Default, PartialEq)]
#[serde(default)]
pub struct Peer {
    /// 对方申请连接时填写的职位，仅用于展示。
    #[serde(skip_serializing_if = "String::is_empty")]
    pub position: String,
    /// Base URL of the peer's codex-peer service, e.g. http://10.8.0.21:8765
    pub url: String,
    /// Token I send when calling this peer.
    pub outbound_token: String,
    /// sha256 of the token this peer must send when calling me.
    pub inbound_token_sha256: String,
    /// Allow this peer to request workspace-write sandbox on my machine.
    pub allow_write: bool,
}

#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
#[serde(default)]
pub struct Config {
    pub name: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub position: String,
    pub listen: String,
    pub public_url: String,
    pub allowed_dirs: Vec<String>,
    pub default_cwd: String,
    /// Default inbound AI backend: "codex" | "claude" | "antigravity" | "kiro" | "custom"
    pub default_backend: String,
    /// Automatically open newly created Codex threads in Codex Desktop (`codex://threads/<id>`)
    pub auto_open_codex: bool,
    /// Show non-intrusive OS desktop notifications when requests arrive or finish
    pub desktop_notify: bool,
    pub approvals: crate::approval::Policy,
    pub max_concurrency: usize,
    pub turn_timeout_sec: u64,
    pub max_turns_per_thread: u32,
    pub max_requests_per_hour: u32,
    pub mcp_wait_sec: u64,
    pub codex_bin: String,
    pub codex_extra_args: Vec<String>,
    pub claude_bin: String,
    pub claude_extra_args: Vec<String>,
    pub agy_bin: String,
    pub agy_extra_args: Vec<String>,
    pub kiro_bin: String,
    pub kiro_extra_args: Vec<String>,
    /// Custom CLI command for new session (prompt passed via stdin; placeholders: {cwd} {sandbox})
    pub custom_cmd: String,
    /// Optional custom CLI command for resume (placeholders: {cwd} {sandbox} {thread_id})
    pub custom_resume_cmd: String,
    /// 个人码只用于提交申请，不能直接访问业务接口。
    #[serde(skip_serializing_if = "String::is_empty")]
    pub invite_token: String,
    /// 等待本机确认的申请，按同事名保存各自独立的凭据摘要。
    #[serde(skip_serializing_if = "BTreeMap::is_empty")]
    pub pending_requests: BTreeMap<String, String>,
    #[serde(skip_serializing_if = "BTreeMap::is_empty")]
    pub pending_positions: BTreeMap<String, String>,
    pub peers: BTreeMap<String, Peer>,
    /// 防止旧的界面快照或 CLI 覆盖刚到达的申请。
    #[serde(skip)]
    pub source_hash: Option<String>,
}

impl Default for Config {
    fn default() -> Self {
        Self {
            name: whoami(),
            position: String::new(),
            listen: "127.0.0.1:8765".into(),
            public_url: String::new(),
            allowed_dirs: vec![],
            default_cwd: String::new(),
            default_backend: "codex".into(),
            auto_open_codex: false,
            desktop_notify: true,
            approvals: Default::default(),
            max_concurrency: 2,
            turn_timeout_sec: 600,
            max_turns_per_thread: 50,
            max_requests_per_hour: 60,
            mcp_wait_sec: 540,
            codex_bin: "codex".into(),
            codex_extra_args: vec![],
            claude_bin: "claude".into(),
            claude_extra_args: vec![],
            agy_bin: "agy".into(),
            agy_extra_args: vec![],
            kiro_bin: "kiro-cli".into(),
            kiro_extra_args: vec![],
            custom_cmd: String::new(),
            custom_resume_cmd: String::new(),
            invite_token: String::new(),
            pending_requests: BTreeMap::new(),
            pending_positions: BTreeMap::new(),
            peers: BTreeMap::new(),
            source_hash: None,
        }
    }
}

#[derive(Debug, Serialize, Deserialize)]
pub struct Invite {
    pub name: String,
    pub url: String,
    pub token: String,
}

pub fn home_dir() -> PathBuf {
    if let Ok(p) = std::env::var("CODEX_PEER_HOME") {
        if !p.is_empty() {
            return PathBuf::from(p);
        }
    }
    dirs::home_dir().unwrap_or_else(|| PathBuf::from(".")).join(".codex-peer")
}

pub fn config_path() -> PathBuf {
    home_dir().join("config.toml")
}

pub fn db_path() -> PathBuf {
    home_dir().join("state.db")
}

pub fn sha256_hex(s: &str) -> String {
    let mut h = Sha256::new();
    h.update(s.as_bytes());
    h.finalize().iter().map(|b| format!("{b:02x}")).collect()
}

pub fn new_token() -> String {
    let mut b = [0u8; 32];
    rand::thread_rng().fill_bytes(&mut b);
    URL_SAFE_NO_PAD.encode(b)
}

/// Constant-time string comparison.
pub fn ct_eq(a: &str, b: &str) -> bool {
    let (a, b) = (a.as_bytes(), b.as_bytes());
    if a.len() != b.len() {
        return false;
    }
    a.iter().zip(b).fold(0u8, |acc, (x, y)| acc | (x ^ y)) == 0
}

fn whoami() -> String {
    std::env::var("USER")
        .or_else(|_| std::env::var("USERNAME"))
        .unwrap_or_else(|_| "me".into())
}

pub const NAME_RULE: &str = "本机名为 1 至 32 个字符，可用汉字、英文字母、数字、短横线和下划线。";

pub fn valid_peer_name(name: &str) -> bool {
    let han = icu_properties::CodePointSetData::new::<icu_properties::props::UnifiedIdeograph>();
    (1..=32).contains(&name.chars().count())
        && name.chars().all(|c| c.is_ascii_alphanumeric() || matches!(c, '-' | '_' | '〇') || han.contains(c))
}

// X-Codex-Peer 只传 ASCII。用名称中不允许的前缀区分 UTF-8 编码与普通名称。
pub fn encode_peer_name(name: &str) -> Result<String> {
    if !valid_peer_name(name) {
        bail!(NAME_RULE);
    }
    Ok(if name.is_ascii() { name.to_owned() } else { format!("~{}", URL_SAFE_NO_PAD.encode(name)) })
}

pub fn decode_peer_name(header: &str) -> Option<String> {
    let name = match header.strip_prefix('~') {
        Some(encoded) => String::from_utf8(URL_SAFE_NO_PAD.decode(encoded).ok()?).ok()?,
        None => header.to_owned(),
    };
    valid_peer_name(&name).then_some(name)
}

pub fn normalize_position(value: &str) -> Result<String> {
    let value = value.trim();
    if value.chars().count() > 32 || value.chars().any(|c| c.is_control() || matches!(c, '\u{2028}' | '\u{2029}')) {
        bail!("职位请填写单行文字，最多 32 个字符");
    }
    Ok(value.to_owned())
}

pub fn display_name(name: &str, position: &str) -> String {
    if position.is_empty() { name.to_owned() } else { format!("{name} · {position}") }
}

impl Config {
    /// 本机使用当前设置。只接收请求的连接没有可查询的地址，展示申请时的职位。
    pub fn peer_position<'a>(&'a self, name: &str, live_position: Option<&'a str>) -> &'a str {
        if name == self.name && self.has_local_peer() {
            return &self.position;
        }
        live_position.unwrap_or_else(|| {
            self.peers.get(name).filter(|p| p.outbound_token.is_empty()).map_or("", |p| p.position.as_str())
        })
    }

    pub fn peer_label(&self, name: &str, live_position: Option<&str>) -> String {
        display_name(name, self.peer_position(name, live_position))
    }

    pub fn pending_label(&self, name: &str) -> String {
        display_name(name, self.pending_positions.get(name).map_or("", String::as_str))
    }

    pub fn exists() -> bool {
        config_path().exists()
    }

    pub fn load() -> Result<Self> {
        let p = config_path();
        let text = std::fs::read_to_string(&p)
            .with_context(|| format!("未找到配置 {}，请先运行 codex-peer init 或打开桌面程序完成设置", p.display()))?;
        let mut cfg: Self = toml::from_str(&text).with_context(|| format!("配置文件格式错误: {}", p.display()))?;
        cfg.source_hash = Some(sha256_hex(&text));
        Ok(cfg)
    }

    pub fn load_or_default() -> Self {
        Self::load().unwrap_or_default()
    }

    pub fn save(&mut self) -> Result<()> {
        let p = config_path();
        std::fs::create_dir_all(p.parent().unwrap())?;
        let lock = std::fs::OpenOptions::new()
            .create(true)
            .truncate(false)
            .read(true)
            .write(true)
            .open(p.with_extension("lock"))?;
        lock.lock()?;
        let current = match std::fs::read_to_string(&p) {
            Ok(text) => Some(sha256_hex(&text)),
            Err(e) if e.kind() == std::io::ErrorKind::NotFound => None,
            Err(e) => return Err(e.into()),
        };
        if current != self.source_hash {
            bail!("配置已更新，请刷新后重试");
        }
        let text = toml::to_string_pretty(self)?;
        let tmp = p.with_extension("tmp");
        let mut options = std::fs::OpenOptions::new();
        options.create(true).truncate(true).write(true);
        #[cfg(unix)]
        {
            use std::os::unix::fs::OpenOptionsExt;
            options.mode(0o600);
        }
        let mut file = options.open(&tmp)?;
        secure(&tmp);
        std::io::Write::write_all(&mut file, text.as_bytes())?;
        drop(file);
        std::fs::rename(&tmp, &p)?;
        self.source_hash = Some(sha256_hex(&text));
        Ok(())
    }

    pub fn advertised_url(&self) -> String {
        if !self.public_url.trim().is_empty() {
            return self.public_url.trim().trim_end_matches('/').to_string();
        }
        let (host, port) = self.listen.rsplit_once(':').unwrap_or(("127.0.0.1", "8765"));
        let host = host.trim_matches(|c| c == '[' || c == ']');
        let host = if host == "0.0.0.0" || host == "::" || host.is_empty() { guess_ip() } else { host.to_string() };
        format!("http://{host}:{port}")
    }

    /// Return an allowed, existing, canonical working directory.
    pub fn resolve_cwd(&self, cwd: Option<&str>) -> Result<PathBuf> {
        let allowed: Vec<PathBuf> = self
            .allowed_dirs
            .iter()
            .filter(|d| !d.trim().is_empty())
            .filter_map(|d| dunce::canonicalize(expand(d)).ok())
            .collect();
        if allowed.is_empty() {
            bail!("对方未配置可访问目录（allowed_dirs），拒绝执行");
        }
        let target = match cwd.filter(|c| !c.trim().is_empty()) {
            Some(c) => expand(c),
            None if !self.default_cwd.trim().is_empty() => expand(&self.default_cwd),
            None => allowed[0].clone(),
        };
        let target = dunce::canonicalize(&target).map_err(|_| anyhow!("目录不存在: {}", target.display()))?;
        if !target.is_dir() {
            bail!("不是目录: {}", target.display());
        }
        if allowed.iter().any(|a| target.starts_with(a)) {
            Ok(target)
        } else {
            let list: Vec<String> = allowed.iter().map(|a| a.display().to_string()).collect();
            bail!("目录 {} 不在允许列表中: {:?}", target.display(), list)
        }
    }

    pub fn personal_invite(&self) -> Result<String> {
        if !valid_peer_name(&self.name) {
            bail!("请先在设置中填写有效的本机名");
        }
        if self.invite_token.is_empty() {
            bail!("请先生成我的邀请码");
        }
        let inv = Invite { name: self.name.clone(), url: self.advertised_url(), token: self.invite_token.clone() };
        Ok(format!("cpinv2.{}", URL_SAFE_NO_PAD.encode(serde_json::to_vec(&inv)?)))
    }

    pub fn reset_invite(&mut self, generate: bool) {
        self.invite_token = if generate { new_token() } else { String::new() };
        self.pending_requests.clear();
        self.pending_positions.clear();
    }

    /// 返回是否已经批准。只有提交完全相同的申请才可以重试。
    pub fn request_pairing(&mut self, peer: &str, hash: &str, position: &str) -> Result<bool> {
        let position = normalize_position(position)?;
        if !valid_peer_name(peer) || peer == self.name {
            bail!("本机名无效或与邀请人重名，请先修改本机名");
        }
        if hash.len() != 64
            || !hash.bytes().all(|b| b.is_ascii_hexdigit())
            || self.invite_token.is_empty()
            || ct_eq(hash, &sha256_hex(&self.invite_token))
        {
            bail!("申请凭据无效");
        }
        if let Some(existing) = self.peers.get(peer).filter(|p| !p.inbound_token_sha256.is_empty()) {
            if ct_eq(hash, &existing.inbound_token_sha256) {
                return Ok(true);
            }
            bail!("已有同名授权，请联系对方核对本机名");
        }
        if let Some(old) = self.pending_requests.get(peer) {
            if !ct_eq(hash, old) {
                bail!("已有同名申请，请联系对方核对确认码");
            }
        } else {
            if self.pending_requests.len() >= 100 {
                bail!("待确认列表已满，请稍后再试");
            }
            self.pending_requests.insert(peer.to_string(), hash.to_string());
        }
        if position.is_empty() {
            self.pending_positions.remove(peer);
        } else {
            self.pending_positions.insert(peer.to_owned(), position);
        }
        Ok(false)
    }

    pub fn review_pairing(&mut self, peer: &str, confirm: &str, approve: bool) -> Result<()> {
        let hash = self.pending_requests.get(peer).ok_or_else(|| anyhow!("申请已失效"))?;
        if confirm.len() != 12 || hash.len() != 64 || !hash.starts_with(confirm) {
            bail!("确认码不匹配，请刷新待确认列表");
        }
        if approve {
            if peer == self.name
                || !valid_peer_name(peer)
                || self.peers.get(peer).is_some_and(|p| !p.inbound_token_sha256.is_empty())
            {
                bail!("同名连接已存在，无法覆盖");
            }
            let entry = self.peers.entry(peer.to_string()).or_default();
            entry.position = self.pending_positions.get(peer).cloned().unwrap_or_default();
            entry.inbound_token_sha256 = hash.clone();
            entry.allow_write = false;
        }
        self.pending_requests.remove(peer);
        self.pending_positions.remove(peer);
        Ok(())
    }

    /// 自己的有效邀请码走本机连接。只有添加其他人时才返回用于提交申请的个人码密钥。
    pub fn import_invite(&mut self, invite: &str) -> Result<(String, Option<String>)> {
        let raw = invite.trim().strip_prefix("cpinv2.").ok_or_else(|| anyhow!("请使用「我的邀请码」生成的个人码"))?;
        let bytes = URL_SAFE_NO_PAD.decode(raw.trim()).map_err(|_| anyhow!("邀请码无法解码"))?;
        let inv: Invite = serde_json::from_slice(&bytes).map_err(|_| anyhow!("邀请码内容无效"))?;
        if !valid_peer_name(&inv.name) {
            bail!("邀请码里的同事名无效: {}", inv.name);
        }
        if inv.name == self.name {
            // 只凭同名不能判断是自己，也不能使用外部提供的地址建立本机连接。
            if self.invite_token.is_empty()
                || !ct_eq(&self.invite_token, &inv.token)
                || inv.url != self.advertised_url()
            {
                bail!("邀请码已失效或其他设备与本机重名，请核对邀请码和本机名");
            }
            return Ok((self.enable_local()?, None));
        }
        if inv.token.trim().is_empty() || inv.url.trim().is_empty() {
            bail!("邀请码缺少连接地址或凭据");
        }
        let url = inv.url.trim_end_matches('/').to_string();
        let entry = self.peers.entry(inv.name.clone()).or_default();
        if entry.outbound_token.is_empty() {
            entry.outbound_token = new_token();
        } else if entry.url != url {
            bail!("已有同名连接且地址不同，请先核对并移除旧连接");
        }
        entry.url = url;
        Ok((inv.name, Some(inv.token)))
    }

    /// 本机改名时一并移动「添加自己」的连接，保留原有凭据和权限。
    pub fn sync_local_peer(&mut self, old_name: &str) -> Result<()> {
        if self.name != old_name && self.peers.contains_key(&self.name) {
            bail!("本机名与已有同事重名，请换一个名称");
        }
        if self.is_local_peer(old_name) {
            if self.name != old_name {
                let local = self.peers.remove(old_name).unwrap();
                self.peers.insert(self.name.clone(), local);
            }
            self.enable_local()?;
        }
        Ok(())
    }

    pub fn has_local_peer(&self) -> bool {
        self.is_local_peer(&self.name)
    }

    fn is_local_peer(&self, name: &str) -> bool {
        self.peers.get(name).is_some_and(|p| {
            !p.outbound_token.is_empty() && ct_eq(&sha256_hex(&p.outbound_token), &p.inbound_token_sha256)
        })
    }

    /// 本机连接使用独立凭据。重复添加只更新本机地址，保留原来的凭据和权限。
    pub fn enable_local(&mut self) -> Result<String> {
        if !valid_peer_name(&self.name) {
            bail!("本机名无效: {}", self.name);
        }
        let (host, port) = self.listen.rsplit_once(':').unwrap_or(("127.0.0.1", "8765"));
        let host = host.trim_matches(|c| c == '[' || c == ']');
        let local_host = match host {
            "0.0.0.0" | "" => "127.0.0.1".to_owned(),
            "::" => "[::1]".to_owned(),
            h if h.contains(':') => format!("[{h}]"),
            h => h.to_owned(),
        };
        if self.peers.contains_key(&self.name) && !self.has_local_peer() {
            bail!("已有同名的其他连接，请先核对本机名");
        }
        let entry = self.peers.entry(self.name.clone()).or_default();
        entry.url = format!("http://{local_host}:{port}");
        if entry.outbound_token.is_empty() {
            entry.outbound_token = new_token();
            entry.inbound_token_sha256 = sha256_hex(&entry.outbound_token);
        }
        Ok(self.name.clone())
    }
}

pub fn expand(p: &str) -> PathBuf {
    let p = p.trim();
    if let Some(rest) = p.strip_prefix("~/").or_else(|| p.strip_prefix("~\\")) {
        if let Some(h) = dirs::home_dir() {
            return h.join(rest);
        }
    }
    PathBuf::from(p)
}

pub fn guess_ip() -> String {
    std::net::UdpSocket::bind("0.0.0.0:0")
        .and_then(|s| {
            s.connect("10.255.255.255:1")?;
            s.local_addr()
        })
        .map(|a| a.ip().to_string())
        .unwrap_or_else(|_| "127.0.0.1".into())
}

#[allow(unused_variables)]
pub fn secure(path: &Path) {
    #[cfg(unix)]
    {
        use std::os::unix::fs::PermissionsExt;
        let _ = std::fs::set_permissions(path, std::fs::Permissions::from_mode(0o600));
    }
}

#[cfg(test)]
mod invite_tests {
    use super::*;

    fn machine(name: &str) -> Config {
        Config { name: name.into(), ..Config::default() }
    }

    fn apply(owner: &mut Config, caller: &mut Config, code: &str) -> String {
        let (name, token) = caller.import_invite(code).unwrap();
        assert_eq!(name, owner.name);
        assert!(token.as_deref() == Some(owner.invite_token.as_str()));
        let outbound = &caller.peers[&name].outbound_token;
        assert_ne!(outbound, &owner.invite_token);
        let hash = sha256_hex(outbound);
        assert!(!owner.request_pairing(&caller.name, &hash, &caller.position).unwrap());
        hash
    }

    #[test]
    fn chinese_names_count_characters_and_round_trip_in_headers() {
        for name in ["张三", "小明-PC_1", "李𠮷", "張小明", &"汉".repeat(32), "alice_2"] {
            assert!(valid_peer_name(name));
            let encoded = encode_peer_name(name).unwrap();
            assert!(encoded.is_ascii());
            assert_eq!(decode_peer_name(&encoded).as_deref(), Some(name));
        }
        assert_eq!(encode_peer_name("alice_2").unwrap(), "alice_2");
        for bad in ["", "张 三", "张.三", "张/三", "小王！", "😀", "x\ny", &"名".repeat(33)] {
            assert!(!valid_peer_name(bad));
            assert!(encode_peer_name(bad).is_err());
            assert!(decode_peer_name(&format!("~{}", URL_SAFE_NO_PAD.encode(bad))).is_none());
        }
        assert!(decode_peer_name("~???").is_none());
        assert!(decode_peer_name("~_w").is_none());
    }

    #[test]
    fn chinese_names_survive_pairing_and_local_rename() {
        let mut owner = machine("后端-张三");
        owner.reset_invite(true);
        let mut applicant = machine("小明_2");
        let code = owner.personal_invite().unwrap();
        let hash = apply(&mut owner, &mut applicant, &code);
        assert!(applicant.peers.contains_key("后端-张三"));
        let mut owner: Config = toml::from_str(&toml::to_string(&owner).unwrap()).unwrap();
        owner.review_pairing("小明_2", &hash[..12], true).unwrap();
        let remote = owner.peers["小明_2"].clone();
        owner.enable_local().unwrap();
        owner.peers.get_mut("后端-张三").unwrap().allow_write = true;
        let local = owner.peers["后端-张三"].clone();
        owner.name = "小明_2".into();
        assert!(owner.sync_local_peer("后端-张三").is_err());
        assert_eq!(owner.peers["小明_2"], remote);
        owner.name = "张三".into();
        owner.sync_local_peer("后端-张三").unwrap();
        assert!(owner.has_local_peer());
        assert_eq!(owner.peers["张三"], local);
        assert!(!owner.peers.contains_key("后端-张三"));
        assert_eq!(owner.peers["小明_2"], remote);
    }

    #[test]
    fn position_is_optional_free_text_and_does_not_change_identity() {
        let mut cfg: Config = toml::from_str("name = 'alice'").unwrap();
        assert!(cfg.position.is_empty());
        cfg.reset_invite(true);
        let code = cfg.personal_invite().unwrap();
        cfg.enable_local().unwrap();
        let original = cfg.peers["alice"].clone();
        cfg.position = normalize_position("  战斗策划 / 系统设计  ").unwrap();
        let mut cfg: Config = toml::from_str(&toml::to_string(&cfg).unwrap()).unwrap();
        assert_eq!(cfg.peer_label("alice", Some("旧职位")), "alice · 战斗策划 / 系统设计");
        assert_eq!(cfg.personal_invite().unwrap(), code);
        cfg.position = normalize_position("  ").unwrap();
        assert_eq!(cfg.peer_label("alice", None), "alice");
        assert_eq!(original, cfg.peers["alice"]);
        assert!(normalize_position("前端\n测试").is_err());
        assert!(normalize_position(&"策".repeat(32)).is_ok());
        assert!(normalize_position(&"策".repeat(33)).is_err());
    }

    #[test]
    fn position_is_bound_to_the_pending_request_and_removed_on_review_or_reset() {
        let mut owner = machine("alice");
        owner.reset_invite(true);
        let code = owner.personal_invite().unwrap();
        let mut caller = machine("bob");
        caller.position = "后端开发".into();
        let hash = apply(&mut owner, &mut caller, &code);
        let mut owner: Config = toml::from_str(&toml::to_string(&owner).unwrap()).unwrap();
        assert!(owner.request_pairing("bob", &sha256_hex("another"), "测试").is_err());
        assert_eq!(owner.pending_label("bob"), "bob · 后端开发");
        owner.review_pairing("bob", &hash[..12], false).unwrap();
        assert!(owner.pending_positions.is_empty());
        apply(&mut owner, &mut caller, &code);
        owner.review_pairing("bob", &hash[..12], true).unwrap();
        assert!(owner.pending_positions.is_empty());
        assert_eq!(owner.peer_label("bob", None), "bob · 后端开发");
        assert_eq!(owner.peer_label("bob", Some("前端")), "bob · 前端");
        assert_eq!(owner.peer_label("bob", Some("")), "bob");
        assert!(!owner.peers["bob"].allow_write);
        assert!(owner.request_pairing("carol", &sha256_hex("carol"), "bad\nname").is_err());
        assert!(owner.pending_requests.is_empty());
        owner.request_pairing("carol", &sha256_hex("carol"), "美术").unwrap();
        owner.reset_invite(false);
        assert!(owner.pending_positions.is_empty());
    }

    #[test]
    fn shared_code_requires_separate_approvals_and_survives_restart() {
        let mut a = machine("alice");
        a.reset_invite(true);
        let code = a.personal_invite().unwrap();
        let mut b = machine("bob");
        let bob = apply(&mut a, &mut b, &code);
        assert_eq!(bob, apply(&mut a, &mut b, &code));
        let carol = apply(&mut a, &mut machine("carol"), &code);
        assert_ne!(bob, carol);
        assert!(a.peers.is_empty());
        let mut a: Config = toml::from_str(&toml::to_string(&a).unwrap()).unwrap();
        assert_eq!(code, a.personal_invite().unwrap());
        assert!(a.review_pairing("bob", "incorrect", true).is_err());
        assert_eq!(a.pending_requests.len(), 2);
        a.review_pairing("bob", &bob[..12], true).unwrap();
        assert!(a.request_pairing("bob", &bob, "").unwrap());
        assert!(!a.peers["bob"].allow_write);
        assert!(!a.peers.contains_key("carol"));
        assert_eq!(a.pending_requests["carol"], carol);
        a.review_pairing("carol", &carol[..12], false).unwrap();
        assert!(!a.peers.contains_key("carol"));
        assert!(!a.request_pairing("carol", &carol, "").unwrap());
        a.reset_invite(false);
        assert!(a.pending_requests.is_empty());
        assert!(a.personal_invite().is_err());
        assert!(a.request_pairing("carol", &carol, "").is_err());
        assert_eq!(a.peers["bob"].inbound_token_sha256, bob);
        a.reset_invite(true);
        assert_ne!(code, a.personal_invite().unwrap());
    }

    #[test]
    fn self_import_is_local_idempotent_and_independent_of_the_shared_code() {
        let mut a = machine("alice");
        a.listen = "0.0.0.0:9001".into();
        a.public_url = "http://example.invalid".into();
        a.reset_invite(true);
        let code = a.personal_invite().unwrap();
        let pending = apply(&mut a, &mut machine("bob"), &code);
        assert_eq!(a.import_invite(&code).unwrap(), ("alice".into(), None));
        assert!(a.has_local_peer());
        assert_eq!(a.peers["alice"].url, "http://127.0.0.1:9001");
        assert_ne!(a.peers["alice"].outbound_token, a.invite_token);
        assert!(!a.peers["alice"].allow_write);
        a.peers.get_mut("alice").unwrap().allow_write = true;
        let original = a.peers["alice"].clone();
        a.import_invite(&code).unwrap();
        a.enable_local().unwrap();
        assert_eq!(a.peers.len(), 1);
        assert_eq!(a.pending_requests.len(), 1);
        assert_eq!(a.pending_requests["bob"], pending);
        a.reset_invite(false);
        assert!(a.import_invite(&code).is_err());
        assert_eq!(a.peers["alice"], original);
    }

    #[test]
    fn only_personal_codes_can_be_imported() {
        let mut a = machine("alice");
        let mut b = machine("bob");
        a.reset_invite(true);
        let code = a.personal_invite().unwrap();
        assert!(b.import_invite(&code.replacen("cpinv2.", "cpinv1.", 1)).is_err());
        assert!(b.peers.is_empty());
        a.peers.insert("alice".into(), Peer { outbound_token: new_token(), ..Default::default() });
        let before = a.clone();
        assert!(a.import_invite(&code).is_err());
        assert_eq!(a, before);
    }

    #[test]
    fn identity_collisions_cannot_replace_a_request_or_local_access() {
        let mut a = machine("alice");
        a.enable_local().unwrap();
        let local = a.peers["alice"].clone();
        a.reset_invite(true);
        let code = a.personal_invite().unwrap();
        let mut other = machine("alice");
        other.reset_invite(true);
        assert!(a.import_invite(&other.personal_invite().unwrap()).is_err());
        other.invite_token = a.invite_token.clone();
        other.public_url = "http://other.invalid".into();
        assert!(a.import_invite(&other.personal_invite().unwrap()).is_err());
        assert!(a.request_pairing("alice", &sha256_hex("fake"), "").is_err());
        assert!(a.request_pairing("bob", &sha256_hex(&a.invite_token), "").is_err());
        let hash = apply(&mut a, &mut machine("bob"), &code);
        assert!(a.request_pairing("bob", &sha256_hex("other"), "").is_err());
        a.review_pairing("bob", &hash[..12], true).unwrap();
        assert!(a.request_pairing("bob", &sha256_hex("other"), "").is_err());
        assert_eq!(a.peers["bob"].inbound_token_sha256, hash);
        assert_eq!(a.peers["alice"], local);
    }

    #[test]
    fn accepting_a_request_preserves_existing_reverse_access() {
        let mut a = machine("alice");
        let mut b = machine("bob");
        b.reset_invite(true);
        let code = b.personal_invite().unwrap();
        let hash = apply(&mut b, &mut a, &code);
        b.review_pairing("alice", &hash[..12], true).unwrap();
        let reverse = a.peers["bob"].outbound_token.clone();
        assert_eq!(sha256_hex(&reverse), b.peers["alice"].inbound_token_sha256);
        a.peers.get_mut("bob").unwrap().allow_write = true;
        a.reset_invite(true);
        let code = a.personal_invite().unwrap();
        let hash = apply(&mut a, &mut b, &code);
        a.review_pairing("bob", &hash[..12], true).unwrap();
        assert!(!a.peers["bob"].allow_write);
        assert_eq!(a.peers["bob"].outbound_token, reverse);
    }
}
