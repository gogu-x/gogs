//! 只在用户点击对应后端的安装按钮后下载。校验和来自各平台的官方发布清单。
use anyhow::{bail, ensure, Context, Result};
use flate2::read::GzDecoder;
use sha2::{Digest, Sha256, Sha512};
use std::fs::{self, File};
use std::io::{Read, Write};
use std::path::{Path, PathBuf};
use std::time::Duration;

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Tool {
    Codex,
    Claude,
    Agy,
    Kiro,
}

pub const TOOLS: [Tool; 4] = [Tool::Codex, Tool::Claude, Tool::Agy, Tool::Kiro];
pub const SUPPORTED: bool = cfg!(all(target_arch = "x86_64", any(target_os = "linux", windows)));

struct Package {
    url: &'static str,
    digest: &'static str,
}

impl Tool {
    pub fn command(self) -> &'static str {
        match self {
            Self::Codex => "codex",
            Self::Claude => "claude",
            Self::Agy => "agy",
            Self::Kiro => "kiro-cli",
        }
    }

    pub fn id(self) -> &'static str {
        match self {
            Self::Kiro => "kiro",
            Self::Agy => "antigravity",
            _ => self.command(),
        }
    }

    pub fn login_args(self) -> &'static [&'static str] {
        if self == Self::Claude {
            &["auth", "login"]
        } else {
            &["login"]
        }
    }

    fn executable(self, windows: bool) -> PathBuf {
        let dir = if self == Self::Codex { "bin" } else { "" };
        Path::new(dir).join(format!("{}{}", self.command(), if windows { ".exe" } else { "" }))
    }

    pub fn path(self) -> Option<PathBuf> {
        if self == Self::Kiro && cfg!(windows) {
            return Some(dirs::data_local_dir()?.join("Kiro-Cli/kiro-cli.exe"));
        }
        let base = dirs::data_local_dir()?.join("codex-peer/cli");
        Some(base.join(self.command()).join(self.executable(cfg!(windows))))
    }

    fn package(self, windows: bool) -> Package {
        match (self, windows) {
            (Self::Kiro, false) => Package {
                url: "https://prod.download.cli.kiro.dev/stable/3.10.3/kirocli-x86_64-linux.tar.gz",
                digest: "6ebc2bdf5da8b84bf8ca1f0cd42347fa82799faa46bbe9a1c0561a56ae628bb2",
            },
            (Self::Kiro, true) => Package {
                url: "https://prod.download.cli.kiro.dev/stable/3.10.3/kiro-cli-x86_64-pc-windows-msvc.msi",
                digest: "1630c02216d1e0fa77fef829dc04f04d5fdd0dc80d31f5a2ce6da4df95e38527",
            },
            (Self::Codex, false) => Package {
                url: "https://registry.npmjs.org/@openai/codex/-/codex-0.177.4-linux-x64.tgz",
                digest: "0d1bc20aa46de24ac3013cb17046151c79e20ac846912943380c995e9d003ded72f45dd91650e734a6529c656d41550f86347f879b7819e4fc8c2a7f9149df17",
            },
            (Self::Codex, true) => Package {
                url: "https://registry.npmjs.org/@openai/codex/-/codex-0.177.4-win32-x64.tgz",
                digest: "0d8b300c6fffe45e84d7f6b9835eb2999579971e7fcdd862634b48306aa3da660e0f6fcb3b7ff29ae6ea8cffc715d31f62fdcbc77d2662bcfc171fd8b1c2fe76",
            },
            (Self::Claude, false) => Package {
                url: "https://downloads.claude.ai/claude-code-releases/2.1.347/linux-x64/claude",
                digest: "4e4eea994ca6eb684ac161b897e1871aa286d900b57cd7a0a813c96cdc394fb9",
            },
            (Self::Claude, true) => Package {
                url: "https://downloads.claude.ai/claude-code-releases/2.1.347/win32-x64/claude.exe",
                digest: "b5a0a64845ce97f00069a31c10278ac5eb66dab56f186e53cd33a12ff66ea7d6",
            },
            (Self::Agy, false) => Package {
                url: "https://storage.googleapis.com/antigravity-public/antigravity-cli/1.5.31-6688508300099584/linux-x64/cli_linux_x64.tar.gz",
                digest: "b9ac5518d117a83a2e785a9d8e82f923a3b90fc2babf412fce90d374d82627a1b40e3b54896420e70b2cb2ecbdd92ba83f14b1400ca543d377da1ade3437bb9b",
            },
            (Self::Agy, true) => Package {
                url: "https://storage.googleapis.com/antigravity-public/antigravity-cli/1.5.31-6688508300099584/windows-x64/cli_windows_x64.exe",
                digest: "3908c615d207cade5a119d94c91dfd00de7e23013fffa5fc7892911991de0fe9a24bd4b0a68a191fdf0cc510d44eb03dfd1ddd801973ee62bc5218986782a65f",
            },
        }
    }

    pub fn install(self, progress: impl Fn(String)) -> Result<()> {
        ensure!(SUPPORTED, "当前平台请在设置里指定已安装的命令");
        let base = dirs::data_local_dir()
            .context("找不到用户数据目录")?
            .join("codex-peer/cli");
        self.download_to(&base, cfg!(windows), progress)
    }

    fn download_to(self, base: &Path, windows: bool, progress: impl Fn(String)) -> Result<()> {
        fs::create_dir_all(base)?;
        let dest = base.join(self.command());
        let pkg = self.package(windows);
        if which::which(dest.join(self.executable(windows))).is_ok() {
            return Ok(());
        }
        ensure!(!dest.exists(), "请检查已有目录 {}", dest.display());
        let response = ureq::AgentBuilder::new()
            .https_only(true)
            .try_proxy_from_env(true)
            .timeout_connect(Duration::from_secs(20))
            .timeout_read(Duration::from_secs(60))
            .build()
            .get(pkg.url)
            .call()
            .context("下载失败，请检查网络")?;
        let total = response
            .header("Content-Length")
            .and_then(|s| s.parse::<u64>().ok())
            .filter(|&n| n > 0);
        let tmp = tempfile::tempdir_in(base)?;
        let file = tmp.path().join(if self == Self::Kiro && windows {
            "kiro.msi"
        } else {
            "download"
        });
        let mut input = response.into_reader();
        let mut out = File::create(&file)?;
        let mut buf = vec![0; 128 * 1024];
        let mut bytes = 0u64;
        let mut last = 0;
        loop {
            let n = input.read(&mut buf)?;
            if n == 0 {
                break;
            }
            bytes += n as u64;
            ensure!(bytes <= 512 * 1024 * 1024, "下载文件超出大小限制");
            out.write_all(&buf[..n])?;
            if bytes - last >= 2 * 1024 * 1024 {
                last = bytes;
                progress(match total {
                    Some(size) => format!("正在下载 {}%", (bytes * 100 / size).min(100)),
                    None => format!("已下载 {} MB", bytes / 1024 / 1024),
                });
            }
        }
        drop(out);
        progress("正在校验和安装…".into());
        self.unpack_verified(&file, &dest, windows, pkg.digest)
    }

    // 同一文件系统中先暂存全部内容，成功后整体发布，检测线程不会看到半成品。
    fn unpack_verified(self, file: &Path, dest: &Path, windows: bool, expected: &str) -> Result<()> {
        let mut input = File::open(file)?;
        let hash = if matches!(self, Self::Claude | Self::Kiro) {
            let mut d = Sha256::new();
            std::io::copy(&mut input, &mut d)?;
            format!("{:x}", d.finalize())
        } else {
            let mut d = Sha512::new();
            std::io::copy(&mut input, &mut d)?;
            format!("{:x}", d.finalize())
        };
        ensure!(hash == expected, "安装包校验失败，请重新下载");
        drop(input);
        if self == Self::Kiro && windows {
            // Windows 官方用户包只提供 MSI。测试中仅验证摘要，不运行安装器。
            #[cfg(all(windows, not(test)))]
            {
                let status = std::process::Command::new("msiexec.exe")
                    .arg("/i")
                    .arg(file)
                    .args(["/passive", "/norestart"])
                    .status()?;
                ensure!(
                    status.success() || status.code() == Some(3010),
                    "Kiro 安装失败，{status}"
                );
                ensure!(
                    self.path().is_some_and(|p| p.is_file()),
                    "安装后未找到 Kiro CLI，请指定命令路径"
                );
            }
            return Ok(());
        }
        let stage = tempfile::tempdir_in(dest.parent().context("安装路径无效")?)?;
        let root = stage.path().join("app");
        if self != Self::Codex {
            fs::create_dir(&root)?;
        }
        let exe = root.join(self.executable(windows));
        match self {
            Self::Codex => {
                let triple = if windows {
                    "x86_64-pc-windows-msvc"
                } else {
                    "x86_64-unknown-linux-musl"
                };
                let mut archive = tar::Archive::new(GzDecoder::new(File::open(file)?));
                archive.unpack(stage.path())?;
                fs::rename(stage.path().join("package/vendor").join(triple), &root)?;
                fs::write(root.join("LICENSE"), include_bytes!("../packaging/codex/LICENSE"))?;
                fs::write(root.join("NOTICE"), include_bytes!("../packaging/codex/NOTICE"))?;
            }
            Self::Kiro | Self::Agy if !windows => {
                let member = if self == Self::Kiro {
                    "kirocli/bin/kiro-cli"
                } else {
                    "antigravity"
                };
                let mut archive = tar::Archive::new(GzDecoder::new(File::open(file)?));
                for entry in archive.entries()? {
                    let mut entry = entry?;
                    if entry.path()?.as_ref() == Path::new(member) && entry.header().entry_type().is_file() {
                        entry.unpack(&exe)?;
                        break;
                    }
                }
            }
            _ => {
                fs::copy(file, &exe)?;
            }
        }
        if !exe.is_file() {
            bail!("安装包缺少可执行文件");
        }
        #[cfg(unix)]
        {
            use std::os::unix::fs::PermissionsExt;
            fs::set_permissions(&exe, fs::Permissions::from_mode(0o755))?;
        }
        fs::rename(root, dest).context("无法保存 CLI，请检查用户目录权限")?;
        Ok(())
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn invalid_download_does_not_publish() {
        let temp = tempfile::tempdir().unwrap();
        let path = temp.path().join("bad");
        fs::write(&path, b"truncated").unwrap();
        for tool in TOOLS {
            for windows in [false, true] {
                let dest = temp.path().join(tool.command());
                assert!(tool
                    .unpack_verified(&path, &dest, windows, tool.package(windows).digest)
                    .is_err());
                assert!(!dest.exists());
            }
        }
    }

    #[test]
    #[ignore = "需要本地官方 Codex CLI 缓存"]
    fn cached_codex_packages() -> Result<()> {
        let tool = Tool::Codex;
        for windows in [false, true] {
            let temp = tempfile::tempdir()?;
            let pkg = tool.package(windows);
            let file = Path::new("target/cli-cache").join(pkg.url.rsplit('/').next().unwrap());
            let dest = temp.path().join("codex");
            tool.unpack_verified(&file, &dest, windows, pkg.digest)?;
            assert!(dest.join(tool.executable(windows)).is_file());
            assert!(dest.join("codex-package.json").is_file());
            assert!(dest
                .join(if windows { "codex-path/rg.exe" } else { "codex-path/rg" })
                .is_file());
        }
        Ok(())
    }

    #[test]
    #[ignore = "需要提供已下载的 Kiro 官方包目录，测试不会运行 MSI"]
    fn cached_kiro_packages() -> Result<()> {
        let tool = Tool::Kiro;
        let cache = PathBuf::from(std::env::var_os("KIRO_TEST_PACKAGES").context("请指定官方包目录")?);
        for windows in [false, true] {
            let pkg = tool.package(windows);
            let tmp = tempfile::tempdir()?;
            let dest = tmp.path().join(tool.command());
            let file = cache.join(pkg.url.rsplit('/').next().unwrap());
            tool.unpack_verified(&file, &dest, windows, pkg.digest)?;
            if !windows {
                assert!(dest.join(tool.executable(false)).is_file());
            }
        }
        Ok(())
    }

    #[test]
    #[ignore = "需联网，下载到测试临时目录"]
    fn download_official_package() -> Result<()> {
        let name = std::env::var("TEST_CLI")?;
        let tool = TOOLS.into_iter().find(|t| t.command() == name).unwrap();
        let windows = std::env::var_os("TEST_WINDOWS").is_some();
        let temp = tempfile::tempdir()?;
        tool.download_to(temp.path(), windows, |_| {})?;
        if tool == Tool::Kiro && windows {
            return Ok(());
        }
        let exe = temp.path().join(tool.command()).join(tool.executable(windows));
        assert!(exe.is_file());
        Ok(())
    }
}
