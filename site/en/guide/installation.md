# Installation & Deployment

Fily is available as a Windows desktop installer, macOS (Apple silicon) disk image, self-contained Linux portable archive (with install script), and Docker image.

## Windows x64 Desktop

1. Download `Fily-Windows-x64-Setup.exe` from the [download page](/en/download).
2. Run the installer. Default location is `%LOCALAPPDATA%\Programs\Fily`, or choose a new empty writable folder during first install.
3. Launch Fily from the Start menu.

::: info Unsigned installer notice
Windows may warn that the installer is unsigned. Verify the file using `SHA256SUMS` from GitHub Releases if needed.
:::

- Before upgrading, choose **Quit Fily** from the system tray.
- Changing the install folder does not move your data directory.

## macOS (Apple silicon) Desktop

1. Download `Fily-macOS-arm64.dmg` from the [download page](/en/download).
2. Open the disk image and drag `Fily.app` into **Applications**, then launch it.

::: info Unnotarized app notice
Apple hasn't notarized the macOS app yet. If macOS blocks launch, allow it in **System Settings → Privacy & Security**.
:::

## Linux Portable Archive & Install Script (Recommended)

The Linux archive requires no `apt`/`dnf`, accesses host drives directly, and includes `fily`, the static workspace, `libvips`/`libheif`, and OpenCV face recognition models. The install script also downloads `ffmpeg` and `ffprobe` directly from upstream Jellyfin FFmpeg releases.

### Quick install

```sh
curl -fsSL https://raw.githubusercontent.com/jerry-tao/fily/main/packaging/linux/install.sh | bash
```

Start manually:

```sh
~/.local/share/fily/fily --path ~/.fily --listen 127.0.0.1:8000
```

### Register as a systemd service

```sh
curl -fsSL https://raw.githubusercontent.com/jerry-tao/fily/main/packaging/linux/install.sh | bash -s -- --systemd --listen 0.0.0.0:8000
```

### All install script options

| Flag | Description |
| --- | --- |
| `--dir <path>` | Installation directory (default: `/opt/fily` for root, `~/.local/share/fily` otherwise) |
| `--data-dir <path>` | Data directory for the systemd unit (default: `/var/lib/fily` for root, `~/.fily` otherwise) |
| `--listen <addr>` | HTTP listen address for the systemd unit (default: `127.0.0.1:8000`) |
| `--version <tag>` | Specific release tag, e.g. `v0.1.2` (default: `latest`) |
| `--repo <owner/repo>` | GitHub repository (default: `jerry-tao/fily`) |
| `--archive <file>` | Install offline from a local `Fily-Linux-*.tar.gz` archive |
| `--skip-ffmpeg` | Skip downloading upstream Jellyfin FFmpeg |
| `--systemd` | Create and enable a systemd service |
| `--uninstall` | Remove Fily binaries and systemd unit (**preserves user data**) |
| `-h`, `--help` | Show help |

Environment variables `FILY_REPO`, `FILY_VERSION`, `FILY_LISTEN`, `FILY_INSTALL_DIR`, and `FILY_DATA_DIR` are also supported.

## Docker

### Quick start

```sh
docker run -d --name fily \
  -p 8000:8000 \
  -v ./fily-data:/data \
  -v /mnt/photos:/mnt/photos \
  ghcr.io/jerry-tao/fily:latest
```

Open `http://127.0.0.1:8000/` in your browser to create the administrator account.

### Using docker-compose.yml

```yaml
services:
  fily:
    image: ghcr.io/jerry-tao/fily:latest
    container_name: fily
    restart: unless-stopped
    ports:
      - "8000:8000"
    volumes:
      - ./fily-data:/data
      # Mount host drives or directories as needed:
      # - /mnt/photos:/mnt/photos
      # - /mnt/backup:/mnt/backup
    # Uncomment for Intel / AMD VAAPI / QSV hardware transcoding on Linux:
    # devices:
    #   - /dev/dri:/dev/dri
```

To build locally from source, uncomment `build: .` and run `docker compose up -d --build`.

## Standalone Server & Media Tool Discovery

When running `fily` / `fily-server` directly, pass `--path` (data directory; defaults to current working directory) and `--listen` (default `127.0.0.1:8000`).

External media tools are resolved in order:

1. Environment variables: `FFMPEG_PATH`, `FFPROBE_PATH`, `VIPS_PATH` (plus `VIPSHEADER_PATH` and `VIPSTHUMBNAIL_PATH` on Windows)
2. Optional `binary/` folder inside the data directory
3. System `PATH`

Desktop builds bundle all required media tools automatically (Jellyfin FFmpeg, libvips, libheif/libde265, LibRaw `dcraw_emu`).

## Default Data Directories

| Platform / Deployment | Data Directory |
| --- | --- |
| Windows desktop | `%LOCALAPPDATA%\Fily\Data\` |
| macOS desktop | `~/Library/Application Support/Fily/` |
| Linux (non-root script) | `~/.fily` |
| Linux (root `systemd`) | `/var/lib/fily` |
| Docker | `/data` inside container (mount to a host volume) |
