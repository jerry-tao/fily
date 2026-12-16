#!/usr/bin/env bash
# Install or update the portable Linux build of Fily and upstream Jellyfin FFmpeg.
set -euo pipefail

REPO="${FILY_REPO:-jerry-tao/fily}"
VERSION="${FILY_VERSION:-latest}"
LISTEN="${FILY_LISTEN:-127.0.0.1:8000}"
INSTALL_DIR="${FILY_INSTALL_DIR:-}"
DATA_DIR="${FILY_DATA_DIR:-}"
LOCAL_ARCHIVE=""
SKIP_FFMPEG=0
SETUP_SYSTEMD=0
UNINSTALL=0

FFMPEG_VERSION="8.1.3-2"
FFMPEG_RELEASE="https://github.com/jellyfin/jellyfin-ffmpeg/releases/download/v${FFMPEG_VERSION}"

usage() {
  cat <<'EOF'
Usage: install.sh [options]

Install the self-contained Linux build of Fily without a system package manager.
FFmpeg and FFprobe are downloaded directly from upstream Jellyfin FFmpeg releases.

Options:
  --dir <path>       Installation directory (default: /opt/fily for root, ~/.local/share/fily otherwise)
  --data-dir <path>  Data directory for systemd unit (default: /var/lib/fily for root, ~/.fily otherwise)
  --listen <addr>    HTTP listen address for systemd unit (default: 127.0.0.1:8000)
  --version <tag>    Release tag to install, e.g. v0.1.0 (default: latest)
  --repo <owner/rep> GitHub repository (default: jerry-tao/fily)
  --archive <file>   Install from a local Fily-Linux-*.tar.gz archive instead of downloading
  --skip-ffmpeg      Skip downloading upstream Jellyfin FFmpeg
  --systemd          Create and enable a systemd service
  --uninstall        Remove installed Fily files and systemd service (preserves user data)
  -h, --help         Show this help message
EOF
}

die() {
  echo "Error: $*" >&2
  exit 1
}

need_cmd() {
  command -v "$1" >/dev/null 2>&1 || die "Required command not found: $1"
}

sha256_file() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | awk '{print $1}'
  elif command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "$1" | awk '{print $1}'
  else
    die "Neither sha256sum nor shasum is installed"
  fi
}

download_file() {
  local url="$1" dest="$2"
  curl -fsSL --retry 3 --output "$dest" "$url"
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --dir)
      [[ $# -ge 2 ]] || die "--dir requires a value"
      INSTALL_DIR="$2"
      shift 2
      ;;
    --data-dir)
      [[ $# -ge 2 ]] || die "--data-dir requires a value"
      DATA_DIR="$2"
      shift 2
      ;;
    --listen)
      [[ $# -ge 2 ]] || die "--listen requires a value"
      LISTEN="$2"
      shift 2
      ;;
    --version)
      [[ $# -ge 2 ]] || die "--version requires a value"
      VERSION="$2"
      shift 2
      ;;
    --repo)
      [[ $# -ge 2 ]] || die "--repo requires a value"
      REPO="$2"
      shift 2
      ;;
    --archive)
      [[ $# -ge 2 ]] || die "--archive requires a value"
      LOCAL_ARCHIVE="$2"
      shift 2
      ;;
    --skip-ffmpeg)
      SKIP_FFMPEG=1
      shift
      ;;
    --systemd)
      SETUP_SYSTEMD=1
      shift
      ;;
    --uninstall)
      UNINSTALL=1
      shift
      ;;
    -h|--help)
      usage
      exit 0
      ;;
    *)
      die "Unknown option: $1 (use --help for usage)"
      ;;
  esac
done

IS_ROOT=0
if [[ "$(id -u)" -eq 0 ]]; then
  IS_ROOT=1
fi

if [[ -z "$INSTALL_DIR" ]]; then
  if [[ "$IS_ROOT" -eq 1 ]]; then
    INSTALL_DIR="/opt/fily"
  else
    INSTALL_DIR="${HOME}/.local/share/fily"
  fi
fi

if [[ -z "$DATA_DIR" ]]; then
  if [[ "$IS_ROOT" -eq 1 ]]; then
    DATA_DIR="/var/lib/fily"
  else
    DATA_DIR="${HOME}/.fily"
  fi
fi

if [[ "$IS_ROOT" -eq 1 ]]; then
  BIN_LINK="/usr/local/bin/fily"
  UNIT_FILE="/etc/systemd/system/fily.service"
else
  BIN_LINK="${HOME}/.local/bin/fily"
  UNIT_FILE="${HOME}/.config/systemd/user/fily.service"
fi

if [[ "$UNINSTALL" -eq 1 ]]; then
  if [[ -f "$UNIT_FILE" ]]; then
    if command -v systemctl >/dev/null 2>&1; then
      if [[ "$IS_ROOT" -eq 1 ]]; then
        systemctl disable --now fily.service >/dev/null 2>&1 || true
      else
        systemctl --user disable --now fily.service >/dev/null 2>&1 || true
      fi
    fi
    rm -f "$UNIT_FILE"
    if command -v systemctl >/dev/null 2>&1; then
      if [[ "$IS_ROOT" -eq 1 ]]; then
        systemctl daemon-reload >/dev/null 2>&1 || true
      else
        systemctl --user daemon-reload >/dev/null 2>&1 || true
      fi
    fi
  fi
  if [[ -L "$BIN_LINK" && "$(readlink -f "$BIN_LINK" 2>/dev/null || true)" == "$(readlink -f "${INSTALL_DIR}/fily" 2>/dev/null || true)" ]]; then
    rm -f "$BIN_LINK"
  fi
  for item in fily vips lib dist media LICENSE NOTICE; do
    rm -rf "${INSTALL_DIR:?}/${item}"
  done
  rmdir "$INSTALL_DIR" 2>/dev/null || true
  echo "Removed Fily from ${INSTALL_DIR}. User data in ${DATA_DIR} was preserved."
  exit 0
fi

[[ "$(uname -s)" == "Linux" ]] || die "This installer only supports Linux."

MACHINE="$(uname -m)"
case "$MACHINE" in
  x86_64|amd64)
    ARCH="x64"
    FFMPEG_ARCHIVE="jellyfin-ffmpeg_${FFMPEG_VERSION}_portable_linux64-gpl.tar.xz"
    FFMPEG_SHA256="1df84d04c4322902dba81c290508cdf3d89524d210b9fe03154bea6c4e3bfbb6"
    ;;
  aarch64|arm64)
    ARCH="arm64"
    FFMPEG_ARCHIVE="jellyfin-ffmpeg_${FFMPEG_VERSION}_portable_linuxarm64-gpl.tar.xz"
    FFMPEG_SHA256="6522585818059cc886363fb1dee86ac9b8579fec3b914337fb92974ef9eb9884"
    ;;
  *)
    die "Unsupported Linux architecture: ${MACHINE} (supported: x86_64, aarch64)"
    ;;
esac

need_cmd tar
if [[ -z "$LOCAL_ARCHIVE" || "$SKIP_FFMPEG" -eq 0 ]]; then
  need_cmd curl
fi
if [[ "$SKIP_FFMPEG" -eq 0 ]]; then
  need_cmd xz
fi

TMPDIR="$(mktemp -d)"
trap 'rm -rf "$TMPDIR"' EXIT

ARCHIVE_NAME="Fily-Linux-${ARCH}.tar.gz"
if [[ -n "$LOCAL_ARCHIVE" ]]; then
  [[ -f "$LOCAL_ARCHIVE" ]] || die "Archive not found: ${LOCAL_ARCHIVE}"
  ARCHIVE_PATH="$LOCAL_ARCHIVE"
else
  if [[ "$VERSION" == "latest" ]]; then
    BASE_URL="https://github.com/${REPO}/releases/latest/download"
  else
    BASE_URL="https://github.com/${REPO}/releases/download/${VERSION}"
  fi
  ARCHIVE_PATH="${TMPDIR}/${ARCHIVE_NAME}"
  SUMS_PATH="${TMPDIR}/SHA256SUMS"
  echo "Downloading ${ARCHIVE_NAME} (${VERSION})..."
  download_file "${BASE_URL}/${ARCHIVE_NAME}" "$ARCHIVE_PATH"
  download_file "${BASE_URL}/SHA256SUMS" "$SUMS_PATH"
  EXPECTED_SHA="$(awk -v name="$ARCHIVE_NAME" '$2 == name {print $1; exit}' "$SUMS_PATH")"
  [[ -n "$EXPECTED_SHA" ]] || die "Could not find ${ARCHIVE_NAME} in SHA256SUMS"
  ACTUAL_SHA="$(sha256_file "$ARCHIVE_PATH")"
  [[ "$ACTUAL_SHA" == "$EXPECTED_SHA" ]] || die "SHA-256 mismatch for ${ARCHIVE_NAME}"
fi

UNPACK="${TMPDIR}/unpack"
mkdir -p "$UNPACK"
tar -xzf "$ARCHIVE_PATH" -C "$UNPACK"
if [[ -x "${UNPACK}/fily/fily" ]]; then
  STAGE="${UNPACK}/fily"
elif [[ -x "${UNPACK}/fily" ]]; then
  STAGE="$UNPACK"
else
  die "Unexpected archive layout in ${ARCHIVE_PATH}"
fi

if [[ "$SKIP_FFMPEG" -eq 0 ]]; then
  FFMPEG_TAR="${TMPDIR}/${FFMPEG_ARCHIVE}"
  echo "Downloading upstream Jellyfin FFmpeg ${FFMPEG_VERSION} (${ARCH})..."
  download_file "${FFMPEG_RELEASE}/${FFMPEG_ARCHIVE}" "$FFMPEG_TAR"
  ACTUAL_FFMPEG_SHA="$(sha256_file "$FFMPEG_TAR")"
  [[ "$ACTUAL_FFMPEG_SHA" == "$FFMPEG_SHA256" ]] || die "SHA-256 mismatch for ${FFMPEG_ARCHIVE}"
  mkdir -p "${STAGE}/media/bin"
  FFMPEG_EXTRACT="${TMPDIR}/ffmpeg"
  mkdir -p "$FFMPEG_EXTRACT"
  tar -xJf "$FFMPEG_TAR" -C "$FFMPEG_EXTRACT"
  for tool in ffmpeg ffprobe; do
    found="$(find "$FFMPEG_EXTRACT" -maxdepth 3 -type f -name "$tool" | head -n 1)"
    [[ -n "$found" ]] || die "Missing ${tool} in ${FFMPEG_ARCHIVE}"
    cp "$found" "${STAGE}/media/bin/${tool}"
    chmod 0755 "${STAGE}/media/bin/${tool}"
  done
fi

echo "Verifying staged binaries..."
"${STAGE}/fily" --version
"${STAGE}/vips" --version
if [[ "$SKIP_FFMPEG" -eq 0 ]]; then
  "${STAGE}/media/bin/ffmpeg" -version | head -n 1
  "${STAGE}/media/bin/ffprobe" -version | head -n 1
fi

mkdir -p "$INSTALL_DIR"
for item in fily vips lib dist media LICENSE NOTICE; do
  if [[ -e "${STAGE}/${item}" ]]; then
    rm -rf "${INSTALL_DIR:?}/${item}"
    cp -a "${STAGE}/${item}" "${INSTALL_DIR}/${item}"
  fi
done

mkdir -p "$(dirname "$BIN_LINK")"
ln -sfn "${INSTALL_DIR}/fily" "$BIN_LINK"

if [[ "$SETUP_SYSTEMD" -eq 1 ]]; then
  need_cmd systemctl
  mkdir -p "$DATA_DIR" "$(dirname "$UNIT_FILE")"
  if [[ "$IS_ROOT" -eq 1 ]]; then
    WANTED_BY="multi-user.target"
  else
    WANTED_BY="default.target"
  fi
  cat >"$UNIT_FILE" <<EOF
[Unit]
Description=Fily personal file manager and backup service
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
ExecStart=${INSTALL_DIR}/fily --path ${DATA_DIR} --listen ${LISTEN}
Restart=on-failure
RestartSec=5

[Install]
WantedBy=${WANTED_BY}
EOF
  if [[ "$IS_ROOT" -eq 1 ]]; then
    systemctl daemon-reload
    systemctl enable --now fily.service
    echo "Enabled and started system service: fily.service"
  else
    systemctl --user daemon-reload
    systemctl --user enable --now fily.service
    echo "Enabled and started user service: fily.service"
  fi
fi

cat <<EOF

Fily has been installed to: ${INSTALL_DIR}
Symlink created at:         ${BIN_LINK}

Quick start:
  ${INSTALL_DIR}/fily --path "${DATA_DIR}" --listen "${LISTEN}"

Then open http://${LISTEN}/ in your browser to create the administrator account.
To allow access from other devices on your LAN, pass e.g. --listen 0.0.0.0:8000.
EOF
