#!/bin/sh
set -eu

REPO="ieuforu/deskclub"
INSTALL_DIR="${DESKCLUB_INSTALL_DIR:-$HOME/.local/bin}"
VERSION="${DESKCLUB_VERSION:-latest}"

OS="$(uname -s)"
ARCH="$(uname -m)"

case "$OS" in
  Darwin) GOOS="darwin" ;;
  Linux)  GOOS="linux" ;;
  *)
    printf 'Unsupported OS: %s (expected Darwin or Linux)\n' "$OS" >&2
    exit 1
    ;;
esac

case "$ARCH" in
  arm64|aarch64) GOARCH="arm64" ;;
  x86_64|amd64)  GOARCH="amd64" ;;
  *)
    printf 'Unsupported architecture: %s (expected arm64 or x86_64)\n' "$ARCH" >&2
    exit 1
    ;;
esac

ASSET="deskclub_${GOOS}_${GOARCH}.tar.gz"
if [ "$VERSION" = "latest" ]; then
  BASE_URL="https://github.com/${REPO}/releases/latest/download"
else
  BASE_URL="https://github.com/${REPO}/releases/download/${VERSION}"
fi

TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT

printf 'Downloading %s...\n' "$ASSET"
curl -fsSL "${BASE_URL}/${ASSET}" -o "${TMP_DIR}/${ASSET}"
curl -fsSL "${BASE_URL}/checksums.txt" -o "${TMP_DIR}/checksums.txt"

EXPECTED="$(awk -v f="$ASSET" '$2 == f { print $1 }' "${TMP_DIR}/checksums.txt")"
if [ -z "$EXPECTED" ]; then
  printf 'Could not find checksum for %s\n' "$ASSET" >&2
  exit 1
fi

if command -v sha256sum >/dev/null 2>&1; then
  ACTUAL="$(sha256sum "${TMP_DIR}/${ASSET}" | awk '{ print $1 }')"
elif command -v shasum >/dev/null 2>&1; then
  ACTUAL="$(shasum -a 256 "${TMP_DIR}/${ASSET}" | awk '{ print $1 }')"
elif command -v openssl >/dev/null 2>&1; then
  ACTUAL="$(openssl dgst -sha256 "${TMP_DIR}/${ASSET}" | sed 's/^.*= *//')"
else
  echo "Error: sha256sum, shasum, or openssl is required to verify checksums" >&2
  exit 1
fi

if [ "$ACTUAL" != "$EXPECTED" ]; then
  printf 'Checksum mismatch for %s\n  expected: %s\n  actual:   %s\n' "$ASSET" "$EXPECTED" "$ACTUAL" >&2
  exit 1
fi

tar -xzf "${TMP_DIR}/${ASSET}" -C "$TMP_DIR"
mkdir -p "$INSTALL_DIR"
install -m 755 "${TMP_DIR}/deskclub" "${INSTALL_DIR}/deskclub"

printf '\nInstalled deskclub to %s/deskclub\n' "$INSTALL_DIR"
case ":$PATH:" in
  *":$INSTALL_DIR:"*) ;;
  *)
    printf '\nAdd %s to your PATH:\n  export PATH="%s:$PATH"\n' "$INSTALL_DIR" "$INSTALL_DIR"
    ;;
esac

printf '\nQuickstart:\n'
printf '  deskclub --demo    # preview the 5-agent lo-fi studio\n'
printf '  deskclub           # watch your real ~/.claude & ~/.codex sessions\n'
