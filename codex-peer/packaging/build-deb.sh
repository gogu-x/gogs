#!/usr/bin/env bash
set -euo pipefail
umask 022

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
PKG="codex-peer"
VER="$(sed -n 's/^version = "\(.*\)"/\1/p' "$ROOT/Cargo.toml" | head -1)"
ARCH="$(dpkg --print-architecture)"
[[ $ARCH == amd64 ]] || { echo "当前 deb 包仅支持 amd64" >&2; exit 1; }
BIN="$ROOT/target/release/$PKG"
STAGE="$ROOT/target/deb-stage/${PKG}_${VER}_${ARCH}"
OUT="$ROOT/target/${PKG}_${VER}_${ARCH}.deb"

(cd "$ROOT" && cargo build --locked --release --target-dir "$ROOT/target")

rm -rf "$STAGE"
mkdir -p \
  "$STAGE/DEBIAN" \
  "$STAGE/usr/bin" \
  "$STAGE/usr/share/applications" \
  "$STAGE/usr/share/icons/hicolor/scalable/apps"

install -m 0755 "$BIN" "$STAGE/usr/bin/$PKG"
install -Dm 0644 "$ROOT/skills/peer-work/SKILL.md" "$STAGE/usr/share/$PKG/skills/peer-work/SKILL.md"
install -m 0644 "$ROOT/packaging/$PKG.desktop" "$STAGE/usr/share/applications/$PKG.desktop"
install -m 0644 "$ROOT/packaging/$PKG.svg" "$STAGE/usr/share/icons/hicolor/scalable/apps/$PKG.svg"

INSTALLED_KB="$(du -sk "$STAGE/usr" | awk '{print $1}')"

cat > "$STAGE/DEBIAN/control" <<EOF
Package: $PKG
Version: $VER
Section: devel
Priority: optional
Architecture: $ARCH
Installed-Size: $INSTALLED_KB
Depends: libc6, libgcc-s1
Maintainer: codex-peer <noreply@localhost>
Description: Peer-to-peer desktop bridge for AI assistants
 Let AI assistants on different machines talk to each other directly
 without a relay server. Includes desktop GUI, inbound service, and MCP server.
EOF

cat > "$STAGE/DEBIAN/postinst" <<'EOF'
#!/bin/sh
set -e
if command -v update-desktop-database >/dev/null 2>&1; then
  update-desktop-database -q /usr/share/applications || true
fi
if command -v gtk-update-icon-cache >/dev/null 2>&1; then
  gtk-update-icon-cache -q -t -f /usr/share/icons/hicolor || true
fi
EOF
chmod 0755 "$STAGE/DEBIAN/postinst"

cp "$STAGE/DEBIAN/postinst" "$STAGE/DEBIAN/postrm"
chmod 0755 "$STAGE/DEBIAN/postrm"

dpkg-deb -Zzstd -z9 --root-owner-group --build "$STAGE" "$OUT"
echo "Built: $OUT"
