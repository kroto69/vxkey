#!/usr/bin/env sh
# Install the latest vxkey release for Linux or macOS.
# Usage: curl -fsSL https://raw.githubusercontent.com/kroto69/vxkey/master/scripts/install.sh | sh
set -eu

os=$(uname -s | tr '[:upper:]' '[:lower:]')
machine=$(uname -m)
case "$machine" in
  x86_64|amd64) arch=amd64 ;;
  aarch64|arm64) arch=arm64 ;;
  *) echo "vxkey: unsupported architecture: $machine" >&2; exit 1 ;;
esac
case "$os" in
  linux|darwin) ;;
  *) echo "vxkey: unsupported OS: $os" >&2; exit 1 ;;
esac

asset="vxkey-$os-$arch"
base="https://github.com/kroto69/vxkey/releases/latest/download"
dir="${VXKEY_BIN_DIR:-$HOME/.local/bin}"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

curl -fsSL "$base/$asset" -o "$tmp/$asset"
curl -fsSL "$base/SHA256SUMS" -o "$tmp/SHA256SUMS"
if command -v sha256sum >/dev/null 2>&1; then
  (cd "$tmp" && grep " $asset\$" SHA256SUMS | sha256sum -c -)
else
  (cd "$tmp" && grep " $asset\$" SHA256SUMS | shasum -a 256 -c -)
fi

mkdir -p "$dir"
install -m 0755 "$tmp/$asset" "$dir/vxkey"
curl -fsSL https://raw.githubusercontent.com/kroto69/vxkey/master/scripts/quickstart.sh -o "$tmp/vxkey-quickstart"
install -m 0755 "$tmp/vxkey-quickstart" "$dir/vxkey-quickstart"
echo "vxkey installed to $dir/vxkey"
echo "setup helper installed to $dir/vxkey-quickstart"
case ":$PATH:" in
  *":$dir:"*) ;;
  *) echo "Add it to PATH: export PATH=\"$dir:\$PATH\"" ;;
esac
