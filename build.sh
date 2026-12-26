#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"
mkdir -p ui dist
export CARGO_TARGET_DIR="${CARGO_TARGET_DIR:-$PWD/engine/target}"
cargo build --manifest-path engine/Cargo.toml --release --locked --target wasm32-unknown-unknown
cp "$CARGO_TARGET_DIR/wasm32-unknown-unknown/release/pingloom_metrics.wasm" ui/metrics.wasm
if command -v x86_64-w64-mingw32-windres >/dev/null; then
  x86_64-w64-mingw32-windres --preprocessor=gcc --preprocessor-arg=-E --preprocessor-arg=-xc -i packaging/pingloom.rc -O coff -o icon_windows_amd64.syso
fi
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -buildvcs=false -trimpath -ldflags="-s -w -H=windowsgui" -o dist/Pingloom.exe .
