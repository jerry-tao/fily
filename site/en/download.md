# Download Fily

<VersionBadge locale="en" />

Download the latest stable installer for your platform. See [GitHub Releases](https://github.com/jerry-tao/fily/releases) for other versions and `SHA256SUMS`.

<QuickDownload locale="en" />

::: tip First launch note
Windows may warn that the installer is unsigned. Apple hasn't notarized the macOS app, so macOS may also warn that it cannot verify the developer. You only need the installer for your platform.
:::

## Linux & Docker

### Option 1: Install script (recommended)

Automatically detects your architecture, downloads and verifies the portable Linux archive, and fetches `ffmpeg` and `ffprobe` from upstream Jellyfin FFmpeg releases:

```sh
curl -fsSL https://raw.githubusercontent.com/jerry-tao/fily/main/packaging/linux/install.sh | bash
```

Pass `--systemd` to register and start a systemd service:

```sh
curl -fsSL https://raw.githubusercontent.com/jerry-tao/fily/main/packaging/linux/install.sh | bash -s -- --systemd --listen 0.0.0.0:8000
```

### Option 2: Docker quick start

```sh
docker run -d --name fily \
  -p 8000:8000 \
  -v ./fily-data:/data \
  -v /mnt/photos:/mnt/photos \
  ghcr.io/jerry-tao/fily:latest
```

Open `http://127.0.0.1:8000/` in your browser to create the administrator account.
