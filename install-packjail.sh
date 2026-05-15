#!/bin/sh
set -eu

repo="${PACKJAIL_REPO:-Icex0/packjail}"
version="${PACKJAIL_VERSION:-latest}"
install_dir="${PACKJAIL_INSTALL_DIR:-/usr/local/bin}"

os="$(uname -s | tr '[:upper:]' '[:lower:]')"
case "$os" in
  darwin) os="darwin" ;;
  linux) os="linux" ;;
  *)
    echo "packjail: unsupported OS: $os" >&2
    echo "Use install-packjail.ps1 on Windows." >&2
    exit 1
    ;;
esac

arch="$(uname -m)"
case "$arch" in
  x86_64|amd64) arch="amd64" ;;
  arm64|aarch64) arch="arm64" ;;
  *)
    echo "packjail: unsupported architecture: $arch" >&2
    exit 1
    ;;
esac

asset="packjail-${os}-${arch}"
base="https://github.com/${repo}/releases"
if [ "$version" = "latest" ]; then
  url="${base}/latest/download/${asset}"
else
  url="${base}/download/${version}/${asset}"
fi

tmpdir="$(mktemp -d 2>/dev/null || mktemp -d -t packjail)"
cleanup() {
  rm -rf "$tmpdir"
}
trap cleanup EXIT INT TERM

bin="${tmpdir}/packjail"
echo "packjail: downloading ${url}"
if command -v curl >/dev/null 2>&1; then
  curl -fsSL "$url" -o "$bin"
elif command -v wget >/dev/null 2>&1; then
  wget -q "$url" -O "$bin"
else
  echo "packjail: curl or wget is required" >&2
  exit 1
fi

chmod 0755 "$bin"
target="${install_dir}/packjail"

if [ -d "$install_dir" ] && [ -w "$install_dir" ]; then
  cp "$bin" "$target"
else
  if ! command -v sudo >/dev/null 2>&1; then
    echo "packjail: ${install_dir} is not writable and sudo is unavailable" >&2
    echo "Set PACKJAIL_INSTALL_DIR to a writable directory." >&2
    exit 1
  fi
  sudo mkdir -p "$install_dir"
  sudo install -m 0755 "$bin" "$target"
fi

echo "packjail: installed to ${target}"
echo "packjail: run 'packjail setup' to enable default install wrapping"
