#!/usr/bin/env bash
# Install a native, per-user Botworks.app from this checkout.
set -euo pipefail

repo="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
install_dir="$HOME/Applications"
skip_embeddings=false
while (( $# )); do
  case "$1" in
    --install-dir) [[ $# -ge 2 ]] || { echo "Missing --install-dir value" >&2; exit 2; }; install_dir="$2"; shift 2 ;;
    --skip-embeddings) skip_embeddings=true; shift ;;
    -h|--help) echo "Usage: scripts/install-macos.sh [--install-dir DIRECTORY] [--skip-embeddings]"; exit 0 ;;
    *) echo "Unknown argument: $1" >&2; exit 2 ;;
  esac
done
fail() { printf 'Botworks installer: %s\n' "$*" >&2; exit 1; }
[[ "$(uname -s)" == Darwin ]] || fail "Run this installer on macOS."
mac_version="$(sw_vers -productVersion)"
awk -v v="$mac_version" 'BEGIN {split(v,a,"."); exit !(a[1]>13 || (a[1]==13 && a[2]>=3))}' || fail "macOS 13.3 or newer is required."
case "$(uname -m)" in
  arm64) arch=arm64; go_arch=arm64; digest=b60a13f4a5aeba0f10e68be8c524a2fd3920a8a683208fcee8507461537a92a3 ;;
  x86_64) arch=x86_64; go_arch=amd64; digest=6747b37b9ee017e8cce6f1456dab8468602682c8fbda2153a97b5a9706dfb250 ;;
  *) fail "Unsupported macOS architecture." ;;
esac
[[ -f "$repo/agent-jk/go.mod" && -f "$repo/desktop/go.mod" ]] || fail "Run from a complete Botworks checkout."
if ! xcode-select -p >/dev/null 2>&1 || ! xcrun --find clang >/dev/null 2>&1; then
  xcode-select --install || true
  fail "Complete Xcode Command Line Tools installation, then run this script again."
fi
# Homebrew can be absent from a newly opened shell on Apple Silicon.
if ! command -v brew >/dev/null 2>&1; then
  for candidate in /opt/homebrew/bin/brew /usr/local/bin/brew; do
    if [[ -x "$candidate" ]]; then PATH="$(dirname "$candidate"):$PATH"; export PATH; break; fi
  done
fi
command -v brew >/dev/null 2>&1 || fail "Install Homebrew from https://brew.sh/ and rerun."
for formula in go node pkgconf openssl@3; do
  if ! brew list --versions "$formula" >/dev/null 2>&1; then brew install "$formula"; fi
done
PATH="$(brew --prefix go)/bin:$(brew --prefix node)/bin:$(brew --prefix pkgconf)/bin:$PATH"
export PATH
export GOWORK=off CGO_ENABLED=1 MACOSX_DEPLOYMENT_TARGET=13.3
export GOOS=darwin GOARCH="$go_arch"
version="$(go env GOVERSION)"
awk -v v="${version#go}" 'BEGIN {split(v,a,"."); exit !(a[1]>1 || (a[1]==1 && a[2]>=26))}' || fail "Go 1.26 or newer is required; upgrade Go with Homebrew."
node -e 'const [major,minor]=process.versions.node.split(".").map(Number); if(major<22 || (major===22&&minor<12))process.exit(1)' || fail "Node.js 22.12 or newer is required; upgrade Node with Homebrew."
openssl="$(brew --prefix openssl@3)"
export PKG_CONFIG_PATH="$openssl/lib/pkgconfig${PKG_CONFIG_PATH:+:$PKG_CONFIG_PATH}"
pkg-config --exists openssl || fail "OpenSSL development files are unavailable."
export CGO_LDFLAGS="-Wl,-headerpad_max_install_names -Wl,-rpath,$openssl/lib"
mkdir -p "$install_dir"
install_dir="$(cd "$install_dir" && pwd)"
app="$install_dir/Botworks.app"
if pgrep -f "$app/Contents/MacOS/karta" >/dev/null 2>&1; then
  fail "Close the running Botworks application before installing an update."
fi
stage="$(mktemp -d "$install_dir/.botworks-install.XXXXXX")"
smoke_pid=""
cleanup() {
  if [[ -n "$smoke_pid" ]]; then
    kill -TERM "$smoke_pid" 2>/dev/null || true
    for _ in {1..10}; do if ! kill -0 "$smoke_pid" 2>/dev/null; then break; fi; sleep 1; done
    kill -KILL "$smoke_pid" 2>/dev/null || true
    wait "$smoke_pid" 2>/dev/null || true
  fi
  if [[ -d "$stage/previous.app" && ! -e "$app" ]]; then
    printf 'Previous installation retained at %s\n' "$stage/previous.app" >&2
  else
    rm -rf "$stage"
  fi
}
trap cleanup EXIT
driver="$repo/third_party/go-ladybug"
driver_commit=42bbf464c74c59088f59691dbd9f204015be3463
mkdir -p "$repo/third_party"
if [[ ! -e "$driver" ]]; then
  git init -q "$stage/driver"
  git -C "$stage/driver" remote add origin https://github.com/LadybugDB/go-ladybug
  git -C "$stage/driver" fetch -q --depth 1 origin "$driver_commit"
  git -C "$stage/driver" checkout -q --detach FETCH_HEAD
  mv "$stage/driver" "$driver"
fi
[[ "$(git -C "$driver" rev-parse HEAD 2>/dev/null)" == "$driver_commit" ]] || fail "The existing LadybugDB driver is not the pinned checkout. Move it aside and rerun."
archive="liblbug-osx-$arch.tar.gz"
if [[ ! -f "$driver/lib/.botworks-0.22.3-$arch" || ! -f "$driver/lib/liblbug.0.22.3.dylib" || ! -f "$driver/lib/lbug.h" ]]; then
  curl --fail --location --retry 2 "https://github.com/LadybugDB/ladybug/releases/download/v0.22.3/$archive" -o "$stage/$archive"
  printf '%s  %s\n' "$digest" "$stage/$archive" | shasum -a 256 -c -
  mkdir -p "$driver/lib"
  tar -xzf "$stage/$archive" -C "$driver/lib"
  touch "$driver/lib/.botworks-0.22.3-$arch"
fi

# Build the UI using the repository's exact package-manager version and lockfile.
(cd "$repo/agent-jk/ui" && npx --yes pnpm@9.15.9 install --frozen-lockfile && npx --yes pnpm@9.15.9 build)
bundle="$stage/Botworks.app"
bin="$bundle/Contents/MacOS"
resources="$bundle/Contents/Resources"
mkdir -p "$bin/third_party/ladybug-ext" "$resources"
cp "$repo/LICENSE" "$resources/LICENSE"
(cd "$repo/shards/memory" && DYLD_LIBRARY_PATH="$openssl/lib:$driver/lib" go run ./tools/lbug-setup "$bin/third_party/ladybug-ext")
(cd "$repo/agent-jk" && go build -tags embedui -o "$bin/agent-jk" . && go build -o "$bin/karta-bridge" ./cmd/karta)
(cd "$repo/desktop" && go build -o "$bin/karta" .)

# Include notices for the linked Go modules, frontend dependencies and
# the native runtime libraries distributed in this application.
node "$repo/scripts/collect-license-notices.mjs" "$resources/THIRD-PARTY-NOTICES.txt"
curl --fail --location --retry 2 https://raw.githubusercontent.com/LadybugDB/ladybug/v0.22.3/LICENSE -o "$resources/LadybugDB-LICENSE.txt"
openssl_license=""
for candidate in "$openssl/LICENSE.txt" "$openssl/LICENSE" "$openssl/share/doc/openssl/LICENSE.txt"; do
  if [[ -f "$candidate" ]]; then openssl_license="$candidate"; break; fi
done
if [[ -n "$openssl_license" ]]; then
  cp "$openssl_license" "$resources/OpenSSL-LICENSE.txt"
else
  openssl_version="$("$openssl/bin/openssl" version | awk '{print $2}')"
  curl --fail --location --retry 2 "https://raw.githubusercontent.com/openssl/openssl/openssl-$openssl_version/LICENSE.txt" -o "$resources/OpenSSL-LICENSE.txt"
fi

# Relocate the engine and the maintained OpenSSL libraries into the app.
cp -P "$driver/lib"/liblbug*.dylib "$bin/"
cp -L "$openssl/lib/libssl.3.dylib" "$openssl/lib/libcrypto.3.dylib" "$bin/"
rewrite_dependency() {
  local binary="$1" dependency name
  while IFS= read -r dependency; do
    name="${dependency##*/}"
    case "$name" in
      liblbug*.dylib|libssl.3.dylib|libcrypto.3.dylib)
        [[ "$dependency" == "@loader_path/$name" ]] || install_name_tool -change "$dependency" "@loader_path/$name" "$binary" ;;
    esac
  done < <(otool -L "$binary" | tail -n +2 | sed -E 's/^[[:space:]]+//; s/ \(compatibility version.*$//')
}
for binary in "$bin/agent-jk" "$bin/liblbug.0.22.3.dylib" "$bin/libssl.3.dylib" "$bin/libcrypto.3.dylib"; do
  rewrite_dependency "$binary"
  codesign --force --sign - "$binary"
done

iconset="$stage/Botworks.iconset"
mkdir "$iconset"
for size in 16 32 128 256 512; do
  sips -z "$size" "$size" "$repo/desktop/icon-512.png" --out "$iconset/icon_${size}x${size}.png" >/dev/null
  sips -z "$((size*2))" "$((size*2))" "$repo/desktop/icon-512.png" --out "$iconset/icon_${size}x${size}@2x.png" >/dev/null
done
iconutil -c icns "$iconset" -o "$resources/Botworks.icns"
cat > "$bundle/Contents/Info.plist" <<'PLIST'
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
  <key>CFBundleIdentifier</key><string>org.wails.karta</string>
  <key>CFBundleName</key><string>Botworks</string>
  <key>CFBundleDisplayName</key><string>Botworks</string>
  <key>CFBundleExecutable</key><string>karta</string>
  <key>CFBundlePackageType</key><string>APPL</string>
  <key>CFBundleIconFile</key><string>Botworks</string>
  <key>CFBundleVersion</key><string>1</string>
  <key>LSMinimumSystemVersion</key><string>13.3</string>
  <key>NSHighResolutionCapable</key><true/>
</dict></plist>
PLIST
plutil -lint "$bundle/Contents/Info.plist"
codesign --force --deep --sign - "$bundle"
codesign --verify --deep --strict "$bundle"
# Smoke the packaged daemon from a throwaway home, without build search paths.
clean_run() { env -u DYLD_LIBRARY_PATH -u DYLD_FALLBACK_LIBRARY_PATH -u DYLD_FRAMEWORK_PATH PATH="/usr/bin:/bin:/usr/sbin:/sbin" "$@"; }
clean_run "$bin/karta" -h >/dev/null
clean_run "$bin/agent-jk" -h >/dev/null
smoke_home="$stage/smoke-home"
mkdir -p "$smoke_home"
free_port=false
for _ in {1..20}; do
  port=$((20000 + RANDOM % 30000))
  if ! nc -z 127.0.0.1 "$port" >/dev/null 2>&1; then free_port=true; break; fi
done
[[ "$free_port" == true ]] || fail "Could not find a free port for the startup check."
# YAML single-quoted strings escape apostrophes by doubling them.
vault_path="$(printf '%s' "$stage/smoke-wards" | sed "s/'/''/g")"
printf "server:\n  address: '127.0.0.1:%s'\nwards:\n  vault_root: '%s'\n" "$port" "$vault_path" > "$smoke_home/config.yaml"
smoke_ticket="$(uuidgen)"
smoke_proof="$(printf '%s' "$smoke_ticket" | shasum -a 256 | awk '{print $1}')"
env -u DYLD_LIBRARY_PATH -u DYLD_FALLBACK_LIBRARY_PATH -u DYLD_FRAMEWORK_PATH PATH="/usr/bin:/bin:/usr/sbin:/sbin" KARTA_DESKTOP_CONNECTOR_TICKET="$smoke_ticket" "$bin/agent-jk" -home "$smoke_home" >"$stage/smoke.log" 2>&1 &
smoke_pid=$!
ready=false
for _ in {1..60}; do
  if ! kill -0 "$smoke_pid" 2>/dev/null; then break; fi
  if curl -fsS --max-time 1 -D "$stage/smoke-headers" -o /dev/null "http://127.0.0.1:$port/healthz" 2>/dev/null &&
     awk -v proof="$smoke_proof" 'tolower($1)=="x-karta-desktop-proof:" {gsub(/\r/,"",$2); if($2==proof) ok=1} END{exit !ok}' "$stage/smoke-headers" &&
     curl -fsS --max-time 1 "http://127.0.0.1:$port/" >/dev/null; then ready=true; break; fi
  sleep 1
done
if [[ "$ready" != true ]]; then tail -30 "$stage/smoke.log" >&2; fail "The packaged daemon failed its startup check."; fi
kill -TERM "$smoke_pid"
for _ in {1..20}; do if ! kill -0 "$smoke_pid" 2>/dev/null; then break; fi; sleep 1; done
if kill -0 "$smoke_pid" 2>/dev/null; then fail "The smoke daemon did not shut down."; fi
wait "$smoke_pid"
smoke_pid=""
if [[ "$skip_embeddings" == false ]]; then clean_run "$bin/agent-jk" --setup; fi

# Replace only the app, with rollback if the final rename fails.
if [[ -e "$app" || -L "$app" ]]; then
  [[ -d "$app" && ! -L "$app" ]] || fail "Installation target is not an application directory: $app"
  [[ "$(/usr/libexec/PlistBuddy -c "Print :CFBundleIdentifier" "$app/Contents/Info.plist" 2>/dev/null)" == org.wails.karta ]] || fail "Existing app does not belong to Botworks: $app"
  mv "$app" "$stage/previous.app"
fi
if ! mv "$bundle" "$app"; then
  if [[ -d "$stage/previous.app" ]]; then mv "$stage/previous.app" "$app"; fi
  fail "Could not install Botworks.app."
fi
printf '\nInstalled: %s\nLaunch: open "%s"\n' "$app" "$app"
