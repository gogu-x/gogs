#!/usr/bin/env bash
# 在 Linux 上交叉编译 Windows x64 程序，生成中文安装包。
set -euo pipefail
cd "$(dirname "$0")/.."
root="$PWD"
target=x86_64-pc-windows-gnu
version=$(sed -n 's/^version = "\(.*\)"/\1/p' Cargo.toml | head -1)
[[ $version =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || { echo "无法读取三段式版本号" >&2; exit 1; }
for tool in cargo x86_64-w64-mingw32-gcc x86_64-w64-mingw32-windres makensis rsvg-convert icotool; do
    command -v "$tool" >/dev/null || { echo "缺少构建工具 $tool" >&2; exit 1; }
done

mkdir -p target
stage=$(mktemp -d "$root/target/windows.XXXXXXXX")
trap 'rm -rf -- "$stage"' EXIT
output="$root/target/codex-peer_${version}_windows_x64_setup.exe"

# 从同一份 SVG 生成多分辨率图标，供资源管理器和安装向导使用。
for size in 16 24 32 48 64 128; do
    rsvg-convert -w "$size" -h "$size" packaging/codex-peer.svg -o "$stage/$size.png"
done
(
    cd "$stage"
    icotool -c -o app.ico 16.png 24.png 32.png 48.png 64.png 128.png
    cat > app.rc <<EOF
1 ICON "app.ico"
1 VERSIONINFO
FILEVERSION ${version//./,},0
PRODUCTVERSION ${version//./,},0
FILEOS 0x40004
FILETYPE 1
BEGIN
  BLOCK "StringFileInfo"
  BEGIN
    BLOCK "040904B0"
    BEGIN
      VALUE "FileDescription", "Codex Peer"
      VALUE "FileVersion", "$version"
      VALUE "OriginalFilename", "codex-peer.exe"
      VALUE "ProductName", "Codex Peer"
      VALUE "ProductVersion", "$version"
    END
  END
  BLOCK "VarFileInfo"
  BEGIN
    VALUE "Translation", 0x0409, 1200
  END
END
EOF
    x86_64-w64-mingw32-windres -i app.rc -O coff -o app.res.o
)

export CARGO_TARGET_DIR="${CARGO_TARGET_DIR:-$root/target}"
cargo rustc --locked --release --target "$target" --bin codex-peer -- -C "link-arg=$stage/app.res.o"
cp "$CARGO_TARGET_DIR/$target/release/codex-peer.exe" "$stage/"
cp "$root/skills/peer-work/SKILL.md" "$stage/"
makensis -V2 -INPUTCHARSET UTF8 "-DVERSION=$version" "-DSTAGE=$stage" "-DOUTPUT=$output" packaging/windows.nsi
echo "已生成 $output"
