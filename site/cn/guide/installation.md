# 安装与部署详解

Fily 提供 Windows 桌面版、macOS（Apple 芯片）桌面版、Linux 便携包（含安装脚本）和 Docker 镜像四种使用方式。

## Windows x64 桌面版

1. 从[下载页](/cn/download)获取 `Fily-Windows-x64-Setup.exe`。
2. 运行安装程序。默认安装到 `%LOCALAPPDATA%\Programs\Fily`，首次安装也可选择新的或空的可写目录。
3. 安装后从开始菜单启动 Fily。

::: info 未签名提示
Windows 安装包尚未签名，系统可能会弹出「已保护你的电脑」或无法验证发布者提示，确认来源后点击「仍要运行」即可。可用 Release 中的 `SHA256SUMS` 校验文件完整性。
:::

- 升级前请先从系统托盘点击 **「退出 Fily」**。
- 更改程序安装位置不会移动账户、索引、设置和日志数据。

## macOS（Apple 芯片）桌面版

1. 从[下载页](/cn/download)获取 `Fily-macOS-arm64.dmg`。
2. 打开磁盘映像，将 `Fily.app` 拖入「应用程序」目录后启动。

::: info 未公证提示
macOS 应用未经 Apple 公证，首次打开时系统可能提示无法验证开发者。请在系统设置「隐私与安全性」中允许打开。
:::

## Linux 便携包与安装脚本（推荐）

Linux 便携包免安装、不依赖 `apt`/`dnf`，直接访问宿主机任意硬盘，内含 `fily`、静态工作空间、`libvips`/`libheif` 和 OpenCV 人脸识别模型；脚本还会直接从上游 Jellyfin FFmpeg 拉取 `ffmpeg` 和 `ffprobe`。

### 一键安装

```sh
curl -fsSL https://raw.githubusercontent.com/jerry-tao/fily/main/packaging/linux/install.sh | bash
```

安装后手动启动：

```sh
~/.local/share/fily/fily --path ~/.fily --listen 127.0.0.1:8000
```

### 注册为 systemd 服务

```sh
curl -fsSL https://raw.githubusercontent.com/jerry-tao/fily/main/packaging/linux/install.sh | bash -s -- --systemd --listen 0.0.0.0:8000
```

### 安装脚本全部参数

| 参数 | 说明 |
| --- | --- |
| `--dir <path>` | 安装目录（root 默认 `/opt/fily`，普通用户默认 `~/.local/share/fily`） |
| `--data-dir <path>` | `systemd` 服务使用的数据目录（root 默认 `/var/lib/fily`，普通用户默认 `~/.fily`） |
| `--listen <addr>` | `systemd` 服务的 HTTP 监听地址（默认 `127.0.0.1:8000`） |
| `--version <tag>` | 指定安装的 Release 标签，例如 `v0.1.2`（默认 `latest`） |
| `--repo <owner/repo>` | 指定 GitHub 仓库（默认 `jerry-tao/fily`） |
| `--archive <file>` | 使用本地 `Fily-Linux-*.tar.gz` 离线安装，跳过下载 |
| `--skip-ffmpeg` | 跳过下载上游 Jellyfin FFmpeg |
| `--systemd` | 创建并启用 `systemd` 服务 |
| `--uninstall` | 卸载 Fily 程序与 `systemd` 服务（**保留用户数据目录**） |
| `-h`, `--help` | 显示帮助信息 |

也支持通过环境变量 `FILY_REPO`、`FILY_VERSION`、`FILY_LISTEN`、`FILY_INSTALL_DIR`、`FILY_DATA_DIR` 覆盖默认值。

## Docker 部署

### 快速启动

```sh
docker run -d --name fily \
  -p 8000:8000 \
  -v ./fily-data:/data \
  -v /mnt/photos:/mnt/photos \
  ghcr.io/jerry-tao/fily:latest
```

启动后在浏览器打开 `http://127.0.0.1:8000/` 创建管理员账户。

### 使用 docker-compose.yml

仓库根目录提供了可直接使用的 `docker-compose.yml`：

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
      # 按需挂载宿主机硬盘或目录：
      # - /mnt/photos:/mnt/photos
      # - /mnt/backup:/mnt/backup
    # 如需在 Linux 上使用 Intel / AMD 核显 VAAPI / QSV 硬件转码：
    # devices:
    #   - /dev/dri:/dev/dri
```

如需从源码本地构建镜像，把 `build: .` 取消注释后运行 `docker compose up -d --build`。

## 独立服务与媒体工具查找顺序

直接运行 `fily` / `fily-server` 独立服务时，启动参数支持 `--path`（数据目录，省略时为当前工作目录）和 `--listen`（默认 `127.0.0.1:8000`）。

外部媒体工具按以下顺序查找：

1. 环境变量：`FFMPEG_PATH`、`FFPROBE_PATH`、`VIPS_PATH`（Windows 还支持 `VIPSHEADER_PATH` 和 `VIPSTHUMBNAIL_PATH`）
2. 数据目录下可选的 `binary/` 目录
3. 系统 `PATH`

桌面版直接使用安装包随附的媒体工具（Jellyfin FFmpeg、libvips、libheif/libde265、LibRaw `dcraw_emu`），无需额外安装。

## 应用数据目录

账户、索引、设置和日志都保存在数据目录中。备份 Fily 配置和人物整理结果时，请一并备份其中的 `fily.db` 和 `settings.db`。

| 平台 / 部署方式 | 默认数据目录 |
| --- | --- |
| Windows 桌面版 | `%LOCALAPPDATA%\Fily\Data\` |
| macOS 桌面版 | `~/Library/Application Support/Fily/` |
| Linux（非 root 安装脚本） | `~/.fily` |
| Linux（root `systemd`） | `/var/lib/fily` |
| Docker | 容器内 `/data`（建议挂载到宿主机持久化目录） |
